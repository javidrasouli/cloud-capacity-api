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
	provisioner ports.ResourceProvisioner
	lookup      ports.ResourceLookup
	expirer     ports.HoldExpirer
	releaser    ports.AllocationReleaser
	metrics     *telemetry.Metrics
	cfg         Config
}

func New(
	allocations ports.AllocationRepository,
	idempotency ports.IdempotencyRepository,
	audit ports.AuditRepository,
	provisioner ports.ResourceProvisioner,
	lookup ports.ResourceLookup,
	expirer ports.HoldExpirer,
	releaser ports.AllocationReleaser,
	metrics *telemetry.Metrics,
	cfg Config,
) *Workers {
	return &Workers{
		allocations: allocations,
		idempotency: idempotency,
		audit:       audit,
		provisioner: provisioner,
		lookup:      lookup,
		expirer:     expirer,
		releaser:    releaser,
		metrics:     metrics,
		cfg:         cfg,
	}
}
