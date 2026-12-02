//go:build e2e

package e2e

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/javidrasouli/cloud-capacity-api/internal/capacity"
	"github.com/javidrasouli/cloud-capacity-api/internal/delivery/http/handler"
	"github.com/javidrasouli/cloud-capacity-api/internal/delivery/http/router"
	"github.com/javidrasouli/cloud-capacity-api/internal/logger"
	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
	"github.com/javidrasouli/cloud-capacity-api/internal/repository/postgres"
	"github.com/javidrasouli/cloud-capacity-api/internal/usecase"
	"github.com/javidrasouli/cloud-capacity-api/internal/worker"
	"go.uber.org/zap"
)

type catalog struct {
	RegionID   string
	CustomerID string
	ProductID  string
	LineKind   model.ResourceKind
	LineAmount int64
}

type envConfig struct {
	HoldTTLOverride time.Duration
	IdempotencyTTL  time.Duration
	PublicIPTotal   int64
	ProductQuota    int
	HookAllocRepo   bool
}

type env struct {
	T       *testing.T
	HTTP    *httptest.Server
	Client  *apiClient
	Workers *worker.Workers
	Store   *postgres.Store

	Pools     *postgres.PoolRepository
	Products  *postgres.ProductRepository
	Customers *postgres.CustomerRepository

	Wallet   *fakeWallet
	Resource *fakeResource
	Alloc    ports.AllocationRepository
	Hook     *allocRepoHook

	Catalog catalog
	Log     *zap.Logger
}

func defaultDSN() string {
	if v := strings.TrimSpace(os.Getenv("E2E_DATABASE_URL")); v != "" {
		return v
	}
	return "postgres://capacity:capacity@127.0.0.1:5432/capacity?sslmode=disable"
}

func newEnv(t *testing.T, cfg envConfig) *env {
	t.Helper()

	if cfg.IdempotencyTTL == 0 {
		cfg.IdempotencyTTL = 24 * time.Hour
	}
	if cfg.PublicIPTotal == 0 {
		cfg.PublicIPTotal = 8
	}
	lineKind := model.KindCPU
	lineAmount := int64(1000)
	if cfg.ProductQuota == 0 {
		cfg.ProductQuota = 100
	}

	gin.SetMode(gin.ReleaseMode)

	if err := logger.InitLogger(logger.Config{LogLevel: "ERROR", LogFormat: "console"}); err != nil {
		t.Fatalf("logger: %v", err)
	}
	log := zap.NewNop()

	ctx := context.Background()
	store, err := postgres.Open(ctx, defaultDSN())
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}

	tag := strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	cat := catalog{
		RegionID:   "e2e-reg-" + tag,
		CustomerID: "e2e-cust-" + tag,
		ProductID:  "e2e-vm-" + tag,
		LineKind:   lineKind,
		LineAmount: lineAmount,
	}
	if err := seedIsolated(ctx, store, cat, cfg); err != nil {
		t.Fatalf("seed: %v", err)
	}

	baseAlloc := postgres.NewAllocationRepository(store.DB)
	var allocRepo ports.AllocationRepository = baseAlloc
	var hook *allocRepoHook
	if cfg.HookAllocRepo {
		hook = wrapAllocationRepo(baseAlloc)
		allocRepo = hook
	}

	idempotency := postgres.NewIdempotencyRepository(store.DB)
	audit := postgres.NewAuditRepository(store.DB)
	notices := postgres.NewWalletNoticeRepository(store.DB)
	customers := postgres.NewCustomerRepository(store.DB)
	pools := postgres.NewPoolRepository(store.DB)
	products := postgres.NewProductRepository(store.DB)
	regions := postgres.NewRegionRepository(store.DB)

	wallet := newFakeWallet()
	resource := newFakeResource()

	allocUC := usecase.NewAllocationUseCase(
		allocRepo,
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
			Notifier:        wallet,
			Notices:         notices,
			Metrics:         nil,
		},
	)

	workers := worker.New(
		allocRepo,
		idempotency,
		audit,
		notices,
		resource,
		resource,
		wallet,
		allocUC,
		allocUC,
		nil,
		worker.Config{
			Provision: worker.ProvisionConfig{
				Interval:      time.Second,
				BatchSize:     20,
				Timeout:       2 * time.Second,
				LeaseDuration: 2 * time.Second,
				RetryInitial:  10 * time.Millisecond,
				RetryMax:      50 * time.Millisecond,
			},
			Sweep: worker.SweepConfig{
				Interval: time.Second,
				Timeout:  5 * time.Second,
				Limit:    100,
			},
		},
	)

	adminUC := usecase.NewAdminUseCase(regions, pools, products, customers, store, workers, allocUC)

	allocH := handler.NewAllocationHandler(allocUC, log)
	adminH := handler.NewAdminHandler(adminUC, log)
	healthH := handler.NewHealthHandler(allocUC, log, func() bool { return true })

	h := router.New(
		allocH,
		adminH,
		healthH,
		log,
		nil,
		router.Timeouts{Request: 30 * time.Second, Sweep: 30 * time.Second},
	)

	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		srv.Close()
		_ = store.Close()
	})

	return &env{
		T:         t,
		HTTP:      srv,
		Client:    newAPIClient(srv.URL),
		Workers:   workers,
		Store:     store,
		Pools:     pools,
		Products:  products,
		Customers: customers,
		Wallet:    wallet,
		Resource:  resource,
		Alloc:     allocRepo,
		Hook:      hook,
		Catalog:   cat,
		Log:       log,
	}
}

func seedIsolated(ctx context.Context, store *postgres.Store, cat catalog, cfg envConfig) error {
	regions := postgres.NewRegionRepository(store.DB)
	pools := postgres.NewPoolRepository(store.DB)
	products := postgres.NewProductRepository(store.DB)
	customers := postgres.NewCustomerRepository(store.DB)

	region, err := model.NewRegion(cat.RegionID, "E2E "+cat.RegionID)
	if err != nil {
		return err
	}

	cpuTotal := cfg.PublicIPTotal * 1000
	if cpuTotal < 1000 {
		cpuTotal = 1000
	}
	pool, err := model.NewPool(cat.RegionID, cat.LineKind, cat.LineKind.DefaultMode(), 1, cpuTotal)
	if err != nil {
		return err
	}

	reqs := []model.Requirement{{Kind: cat.LineKind, Amount: cat.LineAmount}}
	product, err := model.NewProduct(cat.ProductID, "e2e.vm", "E2E VM", cat.RegionID, reqs, nil, 15*time.Minute, true)
	if err != nil {
		return err
	}

	customer, err := model.NewCustomer(cat.CustomerID, "E2E Customer")
	if err != nil {
		return err
	}

	contract, err := model.NewContract(cat.CustomerID, []model.ResourceQuota{
		{RegionID: cat.RegionID, Kind: cat.LineKind, Limit: cpuTotal * 10},
	}, []model.ProductQuota{{ProductID: cat.ProductID, Limit: cfg.ProductQuota}})
	if err != nil {
		return err
	}

	if err := (capacity.Policy{}).MatchProductPools([]model.Pool{pool}, product); err != nil {
		return err
	}

	tx, err := regions.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := regions.InsertWithTx(ctx, tx, region); err != nil {
		return err
	}
	if err := pools.InsertWithTx(ctx, tx, pool); err != nil {
		return err
	}
	if err := products.InsertWithTx(ctx, tx, product); err != nil {
		return err
	}
	if err := customers.InsertWithTx(ctx, tx, customer); err != nil {
		return err
	}
	if err := customers.SaveContract(ctx, tx, contract); err != nil {
		return err
	}
	return regions.CommitTx(tx)
}
