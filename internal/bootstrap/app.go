package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.uber.org/zap"

	"github.com/javidrasouli/cloud-capacity-api/internal/config"
	"github.com/javidrasouli/cloud-capacity-api/internal/delivery/http/handler"
	"github.com/javidrasouli/cloud-capacity-api/internal/delivery/http/router"
	"github.com/javidrasouli/cloud-capacity-api/internal/integration/httpdep"
	"github.com/javidrasouli/cloud-capacity-api/internal/logger"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
	"github.com/javidrasouli/cloud-capacity-api/internal/repository/postgres"
	"github.com/javidrasouli/cloud-capacity-api/internal/telemetry"
	"github.com/javidrasouli/cloud-capacity-api/internal/usecase"
	"github.com/javidrasouli/cloud-capacity-api/internal/worker"
	"github.com/javidrasouli/cloud-capacity-api/pkg/seed"
)

func Run(ctx context.Context, cfg config.Config) (err error) {
	if err := logger.InitLogger(cfg.Log); err != nil {
		return fmt.Errorf("logger: %w", err)
	}

	otelShutdown, metrics, err := telemetry.Setup(ctx, telemetry.Config{
		ServiceName:    cfg.ServiceName,
		ServiceVersion: cfg.ServiceVersion,
		Environment:    cfg.Environment,
		Endpoint:       cfg.OTLPEndpoint,
	})
	if err != nil {
		return fmt.Errorf("telemetry: %w", err)
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = errors.Join(err, otelShutdown(shutCtx))
	}()

	if cfg.OTLPEndpoint != "" {
		logger.EnableOTLP(cfg.ServiceName)
	}
	log := logger.GetLogger()
	defer log.Sync() //nolint:errcheck

	store, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("postgres: %w", err)
	}
	defer func() { err = errors.Join(err, store.Close()) }()

	wallet, walletNotify, provisioner, lookup, err := dependencies(cfg)
	if err != nil {
		return err
	}

	allocations := postgres.NewAllocationRepository(store.DB)
	idempotency := postgres.NewIdempotencyRepository(store.DB)
	audit := postgres.NewAuditRepository(store.DB)
	notices := postgres.NewWalletNoticeRepository(store.DB)
	customers := postgres.NewCustomerRepository(store.DB)
	pools := postgres.NewPoolRepository(store.DB)
	products := postgres.NewProductRepository(store.DB)
	regions := postgres.NewRegionRepository(store.DB)

	allocationUC := usecase.NewAllocationUseCase(
		allocations,
		idempotency,
		audit,
		customers,
		pools,
		products,
		regions,
		store,
		store,
		usecase.AllocationOptions{
			IdempotencyTTL:  cfg.IdempotencyTTL,
			HoldTTLOverride: cfg.HoldTTLOverride,
			Wallet:          wallet,
			Notifier:        walletNotify,
			Notices:         notices,
			Metrics:         metrics,
		},
	)

	workers := worker.New(
		allocations,
		idempotency,
		audit,
		notices,
		provisioner,
		lookup,
		walletNotify,
		allocationUC,
		allocationUC,
		metrics,
		worker.Config{
			Provision: worker.ProvisionConfig{
				Interval:      cfg.ProvisionInterval,
				BatchSize:     cfg.ProvisionBatchSize,
				Timeout:       cfg.ProvisionTimeout,
				LeaseDuration: cfg.ProvisionLeaseDuration,
				RetryInitial:  cfg.ProvisionRetryInitial,
				RetryMax:      cfg.ProvisionRetryMax,
			},
			Reconcile: worker.ReconcileConfig{
				Enabled:   cfg.ReconciliationEnabled,
				DailyTime: cfg.ReconciliationDailyTime,
				Interval:  cfg.ReconciliationInterval,
				BatchSize: cfg.ReconciliationBatchSize,
				Timeout:   cfg.ReconciliationTimeout,
			},
			Sweep: worker.SweepConfig{
				Interval: cfg.SweepInterval,
				Timeout:  cfg.SweepTimeout,
				Limit:    cfg.SweepLimit,
			},
		},
	)

	adminUC := usecase.NewAdminUseCase(
		regions,
		pools,
		products,
		customers,
		store,
		workers,
		allocationUC,
	)

	if cfg.Seed {
		if err := NewSeeder(regions, pools, products, customers).Run(ctx, seed.Demo()); err != nil {
			return fmt.Errorf("seed: %w", err)
		}
		log.Info("catalog ready")
	}

	sweepCtx, cancelSweep := context.WithTimeout(ctx, cfg.SweepTimeout)
	expired, sweepErr := workers.Sweep(sweepCtx, cfg.SweepLimit)
	cancelSweep()
	if sweepErr != nil {
		return fmt.Errorf("startup sweep: %w", sweepErr)
	}
	if expired > 0 {
		log.Info("expired overdue holds on startup", zap.Int("count", expired))
	}

	gin.SetMode(gin.ReleaseMode)
	var accepting atomic.Bool

	allocationHandler := handler.NewAllocationHandler(allocationUC, log)
	adminHandler := handler.NewAdminHandler(adminUC, log)
	healthHandler := handler.NewHealthHandler(allocationUC, log, accepting.Load)

	server := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: router.New(
			allocationHandler,
			adminHandler,
			healthHandler,
			log,
			metrics,
			router.Timeouts{
				Request: cfg.RequestTimeout,
				Sweep:   cfg.SweepTimeout,
			},
		),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      maxDuration(30*time.Second, cfg.SweepTimeout+5*time.Second),
		IdleTimeout:       60 * time.Second,
	}

	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	accepting.Store(true)
	log.Info("listening", zap.String("addr", listener.Addr().String()))

	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()

	workerCtx, stopWorkers := context.WithCancel(context.WithoutCancel(ctx))
	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		workers.RunSweep(workerCtx, log)
	}()
	go func() {
		defer wg.Done()
		workers.RunProvision(workerCtx, log)
	}()
	go func() {
		defer wg.Done()
		workers.RunReconcile(workerCtx, log)
	}()
	go func() {
		defer wg.Done()
		workers.RunWallet(workerCtx, log)
	}()

	var runErr error
	select {
	case runErr = <-serveErr:
		if errors.Is(runErr, http.ErrServerClosed) {
			runErr = nil
		}
	case <-ctx.Done():
	}

	accepting.Store(false)
	stopWorkers()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	shutdownErr := server.Shutdown(shutdownCtx)
	if shutdownErr != nil {
		shutdownErr = errors.Join(shutdownErr, server.Close())
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-shutdownCtx.Done():
		shutdownErr = errors.Join(shutdownErr, shutdownCtx.Err())
	}

	return errors.Join(runErr, shutdownErr)
}

type approvingWallet struct{}

func (approvingWallet) Reserve(context.Context, ports.WalletAuthorization) (bool, error) {
	return true, nil
}

func (approvingWallet) Notify(context.Context, ports.WalletOutcome) error { return nil }

type acceptingResource struct{}

func (acceptingResource) Provision(_ context.Context, req ports.ProvisionRequest) (ports.ProvisionResult, error) {
	return ports.ProvisionResult{ExternalResourceID: "res_" + req.AllocationID}, nil
}

func (acceptingResource) Lookup(_ context.Context, req ports.ResourceLookupRequest) (ports.ResourceLookupResult, error) {
	id := req.ExternalResourceID
	if id == "" {
		id = "res_" + req.AllocationID
	}
	return ports.ResourceLookupResult{Outcome: ports.ResourceExists, ExternalResourceID: id}, nil
}

func dependencies(cfg config.Config) (ports.WalletAuthorizer, ports.WalletNotifier, ports.ResourceProvisioner, ports.ResourceLookup, error) {
	client := &http.Client{
		Timeout:   cfg.DependencyTimeout,
		Transport: otelhttp.NewTransport(http.DefaultTransport),
	}

	stub := approvingWallet{}
	var wallet ports.WalletAuthorizer = stub
	var walletNotify ports.WalletNotifier = stub
	if cfg.WalletServiceURL != "" {
		w, err := httpdep.New(cfg.WalletServiceURL, client, cfg.DependencyAttempts, cfg.DependencyBackoff)
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("wallet client: %w", err)
		}
		wallet = w
		walletNotify = w
	}

	resources := acceptingResource{}
	var provisioner ports.ResourceProvisioner = resources
	var lookup ports.ResourceLookup = resources
	if cfg.ResourceServiceURL != "" {
		r, err := httpdep.New(cfg.ResourceServiceURL, client, cfg.DependencyAttempts, cfg.DependencyBackoff)
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("resource client: %w", err)
		}
		provisioner = r
		lookup = r
	}

	return wallet, walletNotify, provisioner, lookup, nil
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}
