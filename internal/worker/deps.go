package worker

import (
	"go.opentelemetry.io/otel"

	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
	"github.com/javidrasouli/cloud-capacity-api/internal/telemetry"
)

var tracer = otel.Tracer("github.com/javidrasouli/cloud-capacity-api/internal/worker")

type Workers struct {
	allocations ports.AllocationRepository
	idempotency ports.IdempotencyRepository
	audit       ports.AuditRepository
	notices     ports.WalletNoticeRepository
	provisioner ports.ResourceProvisioner
	lookup      ports.ResourceLookup
	wallet      ports.WalletNotifier
	expirer     ports.HoldExpirer
	releaser    ports.AllocationReleaser
	metrics     *telemetry.Metrics
	cfg         Config
}

func New(
	allocations ports.AllocationRepository,
	idempotency ports.IdempotencyRepository,
	audit ports.AuditRepository,
	notices ports.WalletNoticeRepository,
	provisioner ports.ResourceProvisioner,
	lookup ports.ResourceLookup,
	wallet ports.WalletNotifier,
	expirer ports.HoldExpirer,
	releaser ports.AllocationReleaser,
	metrics *telemetry.Metrics,
	cfg Config,
) *Workers {
	return &Workers{
		allocations: allocations,
		idempotency: idempotency,
		audit:       audit,
		notices:     notices,
		provisioner: provisioner,
		lookup:      lookup,
		wallet:      wallet,
		expirer:     expirer,
		releaser:    releaser,
		metrics:     metrics,
		cfg:         cfg,
	}
}
