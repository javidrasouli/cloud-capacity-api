package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

const (
	MaxSweepLimit           = 1000
	IdempotencyCleanupLimit = 500
)

type SweepMaintenanceError struct {
	Err error
}

func (e *SweepMaintenanceError) Error() string {
	if e == nil || e.Err == nil {
		return "sweep maintenance failure"
	}
	return e.Err.Error()
}

func (e *SweepMaintenanceError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func IsSweepMaintenance(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if u, ok := err.(interface{ Unwrap() []error }); ok {
		seen := false
		for _, e := range u.Unwrap() {
			if e == nil {
				continue
			}
			var maint *SweepMaintenanceError
			if !errors.As(e, &maint) {
				return false
			}
			seen = true
		}
		return seen
	}
	var maint *SweepMaintenanceError
	return errors.As(err, &maint)
}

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
				if IsSweepMaintenance(err) {
					log.Error("sweep maintenance", zap.Error(err), zap.Int("expired", expired))
				} else {
					log.Error("sweep", zap.Error(err))
				}
			} else if expired > 0 {
				log.Info("sweep expired holds", zap.Int("count", expired))
			}
		}
	}
}

func (w *Workers) Sweep(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = w.cfg.Sweep.Limit
	}
	if limit > MaxSweepLimit {
		return 0, model.ErrSweepLimit
	}
	tx, err := w.idempotency.BeginTx(ctx)
	if err != nil {
		return sweepResult(ctx, 0, nil, err)
	}
	defer tx.Rollback()
	if _, err := w.idempotency.DeleteExpired(ctx, tx, IdempotencyCleanupLimit); err != nil {
		return sweepResult(ctx, 0, nil, err)
	}
	if err := w.idempotency.CommitTx(tx); err != nil {
		return sweepResult(ctx, 0, nil, err)
	}

	var maintenanceErr error
	n := 0
	attempts := 0
	var after *ports.DueHold
	for n < limit && attempts < MaxSweepLimit {
		if err := ctx.Err(); err != nil {
			return sweepResult(ctx, n, maintenanceErr, err)
		}
		pageSize := limit - n
		if remaining := MaxSweepLimit - attempts; pageSize > remaining {
			pageSize = remaining
		}
		var page []ports.DueHold
		listTx, err := w.allocations.BeginTx(ctx)
		if err != nil {
			return sweepResult(ctx, n, maintenanceErr, err)
		}
		page, err = w.allocations.ListDueHolds(ctx, listTx, pageSize, after)
		if err != nil {
			listTx.Rollback()
			return sweepResult(ctx, n, maintenanceErr, err)
		}
		if err := w.allocations.CommitTx(listTx); err != nil {
			return sweepResult(ctx, n, maintenanceErr, err)
		}
		if len(page) == 0 {
			break
		}
		for i := range page {
			if n >= limit || attempts >= MaxSweepLimit {
				break
			}
			if err := ctx.Err(); err != nil {
				return sweepResult(ctx, n, maintenanceErr, err)
			}
			hold := page[i]
			cursor := hold
			after = &cursor
			attempts++
			ok, err := w.expirer.ExpireDueHold(ctx, hold.ID)
			if err != nil {
				if !isolatedSweepCandidateError(err) {
					return sweepResult(ctx, n, maintenanceErr, fmt.Errorf("expire %s: %w", hold.ID, err))
				}
				maintenanceErr = errors.Join(maintenanceErr, fmt.Errorf("expire %s: %w", hold.ID, err))
				continue
			}
			if ok {
				n++
			}
		}
	}
	return sweepResult(ctx, n, maintenanceErr, nil)
}

func sweepMaintenance(err error) error {
	if err == nil {
		return nil
	}
	return &SweepMaintenanceError{Err: err}
}

func isolatedSweepCandidateError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var domainErr model.ErrorType
	if errors.As(err, &domainErr) {
		return true
	}
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) {
		return true
	}
	var typeErr *json.UnmarshalTypeError
	return errors.As(err, &typeErr)
}

func sweepResult(ctx context.Context, expired int, maintenanceErr, criticalErr error) (int, error) {
	if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(criticalErr, ctxErr) {
		criticalErr = errors.Join(criticalErr, ctxErr)
	}
	if criticalErr != nil {
		if maintenanceErr != nil {
			return expired, errors.Join(sweepMaintenance(maintenanceErr), criticalErr)
		}
		return expired, criticalErr
	}
	return expired, sweepMaintenance(maintenanceErr)
}
