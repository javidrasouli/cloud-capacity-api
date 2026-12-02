package worker

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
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

	limit := cfg.BatchSize
	// The lease is stamped once, at claim. Each item can spend a full Timeout.
	slots := int((cfg.LeaseDuration - cfg.Timeout) / cfg.Timeout)
	if slots < 1 {
		slots = 1
	}
	if slots < limit {
		limit = slots
	}

	claimed, err = w.allocations.ClaimPendingProvisioning(ctx, tx, cfg.LeaseDuration, limit)
	if err != nil {
		return 0, err
	}
	if err := w.allocations.CommitTx(tx); err != nil {
		return 0, err
	}
	if len(claimed) == 0 {
		return 0, nil
	}

	processed := 0
	var failures []error
	for _, alloc := range claimed {
		if err := ctx.Err(); err != nil {
			return processed, errors.Join(append(failures, err)...)
		}

		itemCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
		err := w.provisionOne(itemCtx, alloc)
		cancel()
		processed++
		if err != nil {
			failures = append(failures, fmt.Errorf("provision allocation %s: %w", alloc.ID, err))
		}
	}
	return processed, errors.Join(failures...)
}

func (w *Workers) provisionOne(ctx context.Context, alloc model.Allocation) (err error) {
	ctx, span := tracer.Start(ctx, "provision")
	defer span.End()
	span.SetAttributes(attribute.String("allocation.id", alloc.ID))

	start := time.Now()
	result := "error"
	defer func() {
		if err != nil {
			result = "error"
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		w.metrics.RecordProvision(ctx, result, time.Since(start))
	}()

	leaseToken := alloc.LeaseToken
	lookupCtx, lookupSpan := tracer.Start(ctx, "provision.lookup")
	looked, lookupErr := w.lookup.Lookup(lookupCtx, ports.ResourceLookupRequest{
		AllocationID:       alloc.ID,
		ExternalResourceID: alloc.ExternalResourceID,
		CustomerID:         alloc.CustomerID,
		ProductID:          alloc.ProductID,
		RegionID:           alloc.RegionID,
	})
	lookupSpan.End()
	if lookupErr != nil || looked.Outcome == ports.ResourceUnknown {
		result = "retry"
		reason := lookupErr
		if reason == nil {
			reason = ports.ErrProvisionAmbiguous
		}
		err = w.persistProvisionFailure(ctx, alloc, leaseToken, reason)
		return err
	}
	if looked.Outcome == ports.ResourceExists && looked.ExternalResourceID != "" {
		err = w.finalizeProvisioned(ctx, alloc.ID, leaseToken, looked.ExternalResourceID)
		if err == nil {
			result = "allocated"
		}
		return err
	}

	callCtx, callSpan := tracer.Start(ctx, "provision.call")
	provisioned, provisionErr := w.provisioner.Provision(callCtx, ports.ProvisionRequest{
		AllocationID: alloc.ID,
		CustomerID:   alloc.CustomerID,
		ProductID:    alloc.ProductID,
		RegionID:     alloc.RegionID,
		Quantity:     alloc.Quantity,
		Resources:    append([]model.Line(nil), alloc.Lines...),
	})
	callSpan.End()
	if provisionErr == nil {
		err = w.finalizeProvisioned(ctx, alloc.ID, leaseToken, provisioned.ExternalResourceID)
		if err == nil {
			result = "allocated"
		}
		return err
	}

	if errors.Is(provisionErr, ports.ErrProvisionPermanent) {
		result = "stopped"
	} else {
		result = "retry"
	}
	err = w.persistProvisionFailure(ctx, alloc, leaseToken, provisionErr)
	return err
}

func (w *Workers) finalizeProvisioned(ctx context.Context, allocationID, leaseToken, externalID string) error {
	ctx, span := tracer.Start(ctx, "provision.finalize")
	defer span.End()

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
	ctx, span := tracer.Start(ctx, "provision.failure")
	defer span.End()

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
