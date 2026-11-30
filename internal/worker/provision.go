package worker

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

func (w *Workers) RunProvision(ctx context.Context, log *zap.Logger) {
	cfg := w.cfg.Provision
	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runCtx, cancel := context.WithTimeout(ctx, cfg.Timeout+cfg.LeaseDuration)
			n, err := w.ProcessProvisionBatch(runCtx)
			if ctx.Err() != nil {
				cancel()
				return
			}
			if err != nil {
				log.Error("provisioning batch", zap.Error(err), zap.Int("processed", n))
			} else if n > 0 {
				log.Info("provisioning batch", zap.Int("processed", n))
			}
			cancel()
		}
	}
}

func (w *Workers) ProcessProvisionBatch(ctx context.Context) (int, error) {
	cfg := w.cfg.Provision
	var claimed []model.Allocation
	tx, err := w.allocations.BeginTx(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	claimed, err = w.allocations.ClaimPendingProvisioning(ctx, tx, cfg.LeaseDuration, cfg.BatchSize)
	if err != nil {
		return 0, err
	}
	if err := w.allocations.CommitTx(tx); err != nil {
		return 0, err
	}
	if len(claimed) == 0 {
		return 0, nil
	}

	sem := make(chan struct{}, cfg.Concurrency)
	var wg sync.WaitGroup
	failures := make([]error, len(claimed))
	for i, alloc := range claimed {
		i, alloc := i, alloc
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			itemCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
			defer cancel()
			if err := w.provisionOne(itemCtx, alloc); err != nil {
				failures[i] = fmt.Errorf("provision allocation %s: %w", alloc.ID, err)
			}
		}()
	}
	wg.Wait()
	return len(claimed), errors.Join(failures...)
}

func (w *Workers) provisionOne(ctx context.Context, alloc model.Allocation) error {
	leaseToken := alloc.LeaseToken
	if looked, err := w.lookup.Lookup(ctx, ports.ResourceLookupRequest{
		AllocationID:       alloc.ID,
		ExternalResourceID: alloc.ExternalResourceID,
		CustomerID:         alloc.CustomerID,
		ProductID:          alloc.ProductID,
		RegionID:           alloc.RegionID,
	}); err == nil && looked.Outcome == ports.ResourceExists && looked.ExternalResourceID != "" {
		return w.finalizeProvisioned(ctx, alloc.ID, leaseToken, looked.ExternalResourceID)
	}

	result, err := w.provisioner.Provision(ctx, ports.ProvisionRequest{
		AllocationID: alloc.ID,
		CustomerID:   alloc.CustomerID,
		ProductID:    alloc.ProductID,
		RegionID:     alloc.RegionID,
		Quantity:     alloc.Quantity,
		Resources:    append([]model.Line(nil), alloc.Lines...),
	})
	if err == nil {
		return w.finalizeProvisioned(ctx, alloc.ID, leaseToken, result.ExternalResourceID)
	}
	return w.persistProvisionFailure(ctx, alloc, leaseToken, err)
}

func (w *Workers) finalizeProvisioned(ctx context.Context, allocationID, leaseToken, externalID string) error {
	tx, err := w.allocations.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	alloc, err := w.allocations.GetForUpdate(ctx, tx, allocationID)
	if err != nil {
		return err
	}
	if alloc.Status == model.StatusAllocated {
		return nil
	}
	err = w.allocations.MarkAllocated(ctx, tx, allocationID, leaseToken, externalID)
	if err != nil {
		if errors.Is(err, ports.ErrBusy) {
			return nil
		}
		return err
	}
	if err := w.audit.Append(ctx, tx, model.AuditEvent{
		AllocationID: alloc.ID,
		CustomerID:   alloc.CustomerID,
		Type:         model.EventAllocated,
		Actor:        "provisioning-worker",
		Detail:       map[string]string{"external_resource_id": externalID},
	}); err != nil {
		return err
	}
	return w.allocations.CommitTx(tx)
}

func (w *Workers) persistProvisionFailure(ctx context.Context, alloc model.Allocation, leaseToken string, provErr error) error {
	cfg := w.cfg.Provision
	errMsg := provErr.Error()
	permanent := errors.Is(provErr, ports.ErrProvisionPermanent)

	tx, err := w.allocations.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	cur, err := w.allocations.GetForUpdate(ctx, tx, alloc.ID)
	if err != nil {
		return err
	}
	if cur.Status != model.StatusCommitted || cur.LeaseToken != leaseToken {
		return nil
	}
	if permanent {
		if err := w.allocations.StopProvisionRetries(ctx, tx, alloc.ID, leaseToken, errMsg); err != nil {
			return err
		}
		return w.allocations.CommitTx(tx)
	}
	if err := w.allocations.ScheduleProvisionRetry(ctx, tx, alloc.ID, leaseToken, errMsg, provisionBackoff(cfg, cur.ProvisionAttempts)); err != nil {
		return err
	}
	return w.allocations.CommitTx(tx)
}

func provisionBackoff(cfg ProvisionConfig, attemptsSoFar int) time.Duration {
	delay := cfg.RetryInitial
	for i := 0; i < attemptsSoFar; i++ {
		if delay >= cfg.RetryMax {
			delay = cfg.RetryMax
			break
		}
		delay *= 2
		if delay > cfg.RetryMax {
			delay = cfg.RetryMax
		}
	}
	return time.Duration(rand.Int64N(int64(delay) + 1))
}
