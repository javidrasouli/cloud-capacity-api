//go:build e2e

package e2e

import (
	"context"
	"errors"
	"sync/atomic"

	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
	"github.com/javidrasouli/cloud-capacity-api/internal/repository/postgres"
)

type allocRepoHook struct {
	*postgres.AllocationRepository

	failMarkAllocatedOnce atomic.Bool
	markAllocatedFailed   atomic.Bool

	failCommitOnce atomic.Bool
	commitFailed   atomic.Bool
}

func wrapAllocationRepo(base *postgres.AllocationRepository) *allocRepoHook {
	return &allocRepoHook{AllocationRepository: base}
}

func (r *allocRepoHook) armFailMarkAllocatedOnce() {
	r.failMarkAllocatedOnce.Store(true)
}

func (r *allocRepoHook) armFailCommitOnce() {
	r.failCommitOnce.Store(true)
}

func (r *allocRepoHook) MarkAllocated(ctx context.Context, tx *gorm.DB, id, leaseToken, externalID string) error {
	if r.failMarkAllocatedOnce.Load() && !r.markAllocatedFailed.Swap(true) {
		return errors.New("simulated crash before mark allocated")
	}
	return r.AllocationRepository.MarkAllocated(ctx, tx, id, leaseToken, externalID)
}

func (r *allocRepoHook) CommitTx(tx *gorm.DB) error {
	if r.failCommitOnce.Load() && !r.commitFailed.Swap(true) {
		_ = tx.Rollback()
		return errors.New("simulated postgres commit failure")
	}
	return r.AllocationRepository.CommitTx(tx)
}

// Ensure allocRepoHook satisfies the allocation repository surface used in tests.
var _ ports.AllocationRepository = (*allocRepoHook)(nil)
