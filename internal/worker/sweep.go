package worker

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"

	"github.com/javidrasouli/cloud-capacity-api/internal/logger"
	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

const (
	MaxSweepLimit           = 1000
	IdempotencyCleanupLimit = 500
)

func (w *Workers) RunSweep(ctx context.Context, log *zap.Logger) {
	cfg := w.cfg.Sweep
	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
			expired, err := w.Sweep(runCtx, cfg.Limit)
			cancel()
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				log.Error("sweep", zap.Error(err), zap.Int("expired", expired))
			} else if expired > 0 {
				log.Info("sweep expired holds", zap.Int("count", expired))
			}
		}
	}
}

func (w *Workers) Sweep(ctx context.Context, limit int) (n int, err error) {
	ctx, span := tracer.Start(ctx, "sweep")
	defer span.End()
	defer func() { w.metrics.AddSweepExpired(ctx, n) }()

	if limit <= 0 {
		limit = w.cfg.Sweep.Limit
	}
	if limit > MaxSweepLimit {
		return 0, model.ErrSweepLimit
	}

	tx, err := w.idempotency.BeginTx(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	if _, err := w.idempotency.DeleteExpired(ctx, tx, IdempotencyCleanupLimit); err != nil {
		return 0, err
	}
	if err := w.idempotency.CommitTx(tx); err != nil {
		return 0, err
	}

	var after *ports.DueHold
	for n < limit {
		if err := ctx.Err(); err != nil {
			return n, err
		}

		page, err := w.allocations.ListDueHolds(ctx, limit-n, after)
		if err != nil {
			return n, err
		}
		if len(page) == 0 {
			break
		}

		for i := range page {
			if n >= limit {
				break
			}
			if err := ctx.Err(); err != nil {
				return n, err
			}

			hold := page[i]
			cursor := hold
			after = &cursor
			ok, err := w.expirer.ExpireDueHold(ctx, hold.ID)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return n, err
				}
				if log := logger.GetLogger(); log != nil {
					log.Error("sweep hold", zap.String("allocation_id", hold.ID), zap.Error(err))
				}
				continue
			}
			if ok {
				n++
			}
		}
	}
	return n, nil
}
