package worker

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

const actorReconciliation = "reconciliation-worker"

func (w *Workers) RunReconcile(ctx context.Context, log *zap.Logger) {
	cfg := w.cfg.Reconcile
	if !cfg.Enabled {
		return
	}
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		wait := nextReconcileWait(cfg)
		timer = time.NewTimer(wait)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			runCtx, cancel := context.WithTimeout(ctx, max(5*time.Minute, cfg.Timeout*time.Duration(cfg.BatchSize)))
			checked, released, unknown, err := w.ProcessReconcile(runCtx)
			if ctx.Err() != nil {
				cancel()
				return
			}
			if err != nil {
				log.Error("reconciliation", zap.Error(err),
					zap.Int("checked", checked), zap.Int("released", released), zap.Int("unknown", unknown))
			} else {
				log.Info("reconciliation",
					zap.Int("checked", checked), zap.Int("released", released), zap.Int("unknown", unknown))
			}
			cancel()
		}
		timer.Stop()
	}
}

func nextReconcileWait(cfg ReconcileConfig) time.Duration {
	if cfg.Interval > 0 {
		return cfg.Interval
	}
	now := time.Now().UTC()
	hour, min := 0, 0
	if _, err := fmt.Sscanf(cfg.DailyTime, "%d:%d", &hour, &min); err != nil {
		hour, min = 0, 0
	}
	next := time.Date(now.Year(), now.Month(), now.Day(), hour, min, 0, 0, time.UTC)
	if !next.After(now) {
		next = next.Add(24 * time.Hour)
	}
	return next.Sub(now)
}

func (w *Workers) ProcessReconcile(ctx context.Context) (checked, released, unknown int, err error) {
	cfg := w.cfg.Reconcile
	afterID := ""
	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return checked, released, unknown, errors.Join(err, ctxErr)
		}
		var page []model.Allocation
		tx, txErr := w.allocations.BeginTx(ctx)
		if txErr != nil {
			return checked, released, unknown, errors.Join(err, txErr)
		}
		var listErr error
		page, listErr = w.allocations.ListAllocatedPage(ctx, tx, afterID, cfg.BatchSize)
		if listErr != nil {
			tx.Rollback()
			return checked, released, unknown, errors.Join(err, listErr)
		}
		if commitErr := w.allocations.CommitTx(tx); commitErr != nil {
			return checked, released, unknown, errors.Join(err, commitErr)
		}
		if len(page) == 0 {
			return checked, released, unknown, err
		}

		type outcome struct {
			released bool
			unknown  bool
			err      error
		}
		results := make([]outcome, len(page))
		sem := make(chan struct{}, cfg.Concurrency)
		var wg sync.WaitGroup
		for i, alloc := range page {
			i, alloc := i, alloc
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				itemCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
				defer cancel()
				rel, unk, itemErr := w.reconcileOne(itemCtx, alloc)
				results[i] = outcome{released: rel, unknown: unk, err: itemErr}
			}()
		}
		wg.Wait()
		var failures []error
		for _, r := range results {
			if r.err != nil {
				failures = append(failures, r.err)
			}
			checked++
			if r.released {
				released++
			}
			if r.unknown {
				unknown++
			}
		}
		err = errors.Join(append([]error{err}, failures...)...)
		afterID = page[len(page)-1].ID
		if len(page) < cfg.BatchSize {
			return checked, released, unknown, err
		}
	}
}

func (w *Workers) reconcileOne(ctx context.Context, alloc model.Allocation) (released, unknown bool, err error) {
	looked, lookupErr := w.lookup.Lookup(ctx, ports.ResourceLookupRequest{
		AllocationID:       alloc.ID,
		ExternalResourceID: alloc.ExternalResourceID,
		CustomerID:         alloc.CustomerID,
		ProductID:          alloc.ProductID,
		RegionID:           alloc.RegionID,
	})
	if lookupErr != nil || looked.Outcome == ports.ResourceUnknown {
		return false, true, nil
	}
	if looked.Outcome == ports.ResourceExists {
		return false, false, nil
	}
	if looked.Outcome != ports.ResourceNotFound {
		return false, true, nil
	}
	result, rerr := w.releaser.Release(ctx, ports.LifecycleInput{
		AllocationID:   alloc.ID,
		CustomerID:     alloc.CustomerID,
		IdempotencyKey: fmt.Sprintf("reconcile-release:%s", alloc.ID),
		Call:           ports.Call{Actor: actorReconciliation},
	})
	if rerr != nil {
		return false, true, fmt.Errorf("release allocation %s: %w", alloc.ID, rerr)
	}
	if result.HTTPStatus < 200 || result.HTTPStatus >= 300 {
		return false, true, fmt.Errorf("release allocation %s returned HTTP %d", alloc.ID, result.HTTPStatus)
	}
	return true, false, nil
}

func max(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}
