package worker

import (
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

type Workers struct {
	allocations ports.AllocationRepository
	idempotency ports.IdempotencyRepository
	audit       ports.AuditRepository
	provisioner ports.ResourceProvisioner
	lookup      ports.ResourceLookup
	expirer     ports.HoldExpirer
	releaser    ports.AllocationReleaser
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
		cfg:         cfg,
	}
}
