package worker

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/codes"
	"go.uber.org/zap"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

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
			checked, released, unknown, err := w.ProcessReconcile(ctx)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				log.Error("reconciliation", zap.Error(err),
					zap.Int("checked", checked), zap.Int("released", released), zap.Int("unknown", unknown))
			} else {
				log.Info("reconciliation",
					zap.Int("checked", checked), zap.Int("released", released), zap.Int("unknown", unknown))
			}
		}
		timer.Stop()
	}
}

func nextReconcileWait(cfg ReconcileConfig) time.Duration {
	if cfg.Interval > 0 {
		return cfg.Interval
	}
	now := time.Now().UTC()
	var hour, minute int
	fmt.Sscanf(cfg.DailyTime, "%d:%d", &hour, &minute)
	next := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, time.UTC)
	if !next.After(now) {
		next = next.Add(24 * time.Hour)
	}
	return next.Sub(now)
}

func (w *Workers) ProcessReconcile(ctx context.Context) (checked, released, unknown int, err error) {
	ctx, span := tracer.Start(ctx, "reconcile")
	defer span.End()
	defer func() {
		w.metrics.AddReconcile(ctx, "released", released)
		w.metrics.AddReconcile(ctx, "unknown", unknown)
		if err != nil {
			w.metrics.AddReconcile(ctx, "error", 1)
			span.SetStatus(codes.Error, err.Error())
		}
	}()

	cfg := w.cfg.Reconcile
	afterID := ""
	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return checked, released, unknown, errors.Join(err, ctxErr)
		}

		page, listErr := w.allocations.ListAllocatedPage(ctx, afterID, cfg.BatchSize)
		if listErr != nil {
			return checked, released, unknown, errors.Join(err, listErr)
		}
		if len(page) == 0 {
			return checked, released, unknown, err
		}

		for _, alloc := range page {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return checked, released, unknown, errors.Join(err, ctxErr)
			}

			itemCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
			rel, unk, itemErr := w.reconcileOne(itemCtx, alloc)
			cancel()
			checked++
			if rel {
				released++
			}
			if unk {
				unknown++
			}
			if itemErr != nil {
				err = errors.Join(err, itemErr)
			}
		}

		afterID = page[len(page)-1].ID
		if len(page) < cfg.BatchSize {
			return checked, released, unknown, err
		}
	}
}

func (w *Workers) reconcileOne(ctx context.Context, alloc model.Allocation) (released, unknown bool, err error) {
	ctx, span := tracer.Start(ctx, "reconcile.allocation")
	defer span.End()

	lookupCtx, lookupSpan := tracer.Start(ctx, "reconcile.lookup")
	looked, lookupErr := w.lookup.Lookup(lookupCtx, ports.ResourceLookupRequest{
		AllocationID:       alloc.ID,
		ExternalResourceID: alloc.ExternalResourceID,
		CustomerID:         alloc.CustomerID,
		ProductID:          alloc.ProductID,
		RegionID:           alloc.RegionID,
	})
	lookupSpan.End()
	if lookupErr != nil || looked.Outcome == ports.ResourceUnknown {
		return false, true, nil
	}
	if looked.Outcome == ports.ResourceExists {
		return false, false, nil
	}
	if looked.Outcome != ports.ResourceNotFound {
		return false, true, nil
	}
	releaseCtx, releaseSpan := tracer.Start(ctx, "reconcile.release")
	result, rerr := w.releaser.ReleaseMissing(releaseCtx, ports.LifecycleInput{
		AllocationID:   alloc.ID,
		CustomerID:     alloc.CustomerID,
		IdempotencyKey: fmt.Sprintf("reconcile-release:%s", alloc.ID),
		Call:           ports.Call{Actor: ports.ActorReconciliation},
	})
	releaseSpan.End()
	if rerr != nil {
		return false, true, fmt.Errorf("release allocation %s: %w", alloc.ID, rerr)
	}
	if result.HTTPStatus < 200 || result.HTTPStatus >= 300 {
		return false, true, fmt.Errorf("release allocation %s returned HTTP %d", alloc.ID, result.HTTPStatus)
	}
	return true, false, nil
}
