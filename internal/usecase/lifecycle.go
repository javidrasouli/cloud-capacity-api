package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/logger"
	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

const (
	opCommit  = "commit"
	opCancel  = "cancel"
	opRelease = "release"

	// walletRollbackDelay lets a fast commit retry replace rolled_back with committed
	// before the worker releases the reservation.
	walletRollbackDelay = 30 * time.Second
)

// walletSettle is the reservation attempt for this commit, when one was taken.
// recorded is set only if this call wrote the committed notice.
type walletSettle struct {
	attempt  int
	recorded bool
	stale    bool
}

func (uc *AllocationUseCase) Commit(ctx context.Context, in ports.LifecycleInput) (res ports.Result, err error) {
	defer func() { uc.recordAllocation(ctx, opCommit, res, err) }()

	return uc.commit(ctx, in)
}

func (uc *AllocationUseCase) Cancel(ctx context.Context, in ports.LifecycleInput) (res ports.Result, err error) {
	defer func() { uc.recordAllocation(ctx, opCancel, res, err) }()

	return uc.transition(ctx, in, opCancel, "")
}

func (uc *AllocationUseCase) Release(ctx context.Context, in ports.LifecycleInput) (res ports.Result, err error) {
	defer func() { uc.recordAllocation(ctx, opRelease, res, err) }()

	return uc.transition(ctx, in, opRelease, "")
}

func (uc *AllocationUseCase) ReleaseMissing(ctx context.Context, in ports.LifecycleInput) (res ports.Result, err error) {
	defer func() { uc.recordAllocation(ctx, opRelease, res, err) }()

	return uc.transition(ctx, in, opRelease, "confirmed_external_absence")
}

func (uc *AllocationUseCase) releaseForAdmin(ctx context.Context, in ports.LifecycleInput) (res ports.Result, err error) {
	defer func() { uc.recordAllocation(ctx, opRelease, res, err) }()

	return uc.transition(ctx, in, opRelease, "admin")
}

func (uc *AllocationUseCase) commit(ctx context.Context, in ports.LifecycleInput) (ports.Result, error) {
	ctx, span := tracer.Start(ctx, "commit")
	defer span.End()

	hash, err := hashOf(requestIdentity{
		V:            1,
		Op:           opCommit,
		CustomerID:   in.CustomerID,
		AllocationID: in.AllocationID,
	})
	if err != nil {
		return ports.Result{}, err
	}

	rec, err := uc.queries.ReadIdempotency(ctx, in.CustomerID, in.IdempotencyKey)
	if err == nil {
		if rec.RequestHash != hash {
			return ports.Result{}, model.ErrIdempotencyConflict
		}
		if rec.Complete {
			return retry(ctx, func() (ports.Result, error) {
				return uc.transitionOnce(ctx, in, opCommit, hash, nil, "")
			})
		}
	} else if !errors.Is(err, ports.ErrNotFound) {
		return ports.Result{}, repoError(err, "read idempotency record")
	}

	proceed, reserved, attempt, werr := uc.reserveHeld(ctx, in)
	if werr != nil {
		if errors.Is(werr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return ports.Result{}, context.DeadlineExceeded
		}
		if errors.Is(werr, ports.ErrDependencyUnavailable) {
			return ports.Result{}, werr
		}
		return ports.Result{}, fmt.Errorf("%w: reserve wallet: %v", ports.ErrDependencyUnavailable, werr)
	}
	if !proceed {
		return retry(ctx, func() (ports.Result, error) {
			return uc.persistWalletDecline(ctx, in, hash)
		})
	}

	settle := &walletSettle{attempt: attempt}
	result, err := retry(ctx, func() (ports.Result, error) {
		settle.recorded = false
		settle.stale = false
		return uc.transitionOnce(ctx, in, opCommit, hash, settle, "")
	})
	if err != nil {
		settle.recorded = false
	}
	if reserved && !settle.recorded {
		if settle.stale && uc.notifier != nil {
			nerr := uc.notifier.Notify(ctx, ports.WalletOutcome{
				AllocationID: in.AllocationID,
				Outcome:      ports.WalletOutcomeRolledBack,
				Attempt:      attempt,
			})
			if nerr == nil {
				return result, err
			}
			logger.GetLogger().Error("release stale wallet attempt", zap.Error(nerr), zap.String("allocation_id", in.AllocationID))
		}
		uc.recordWalletRollback(ctx, in.AllocationID, attempt)
	}
	return result, err
}

func (uc *AllocationUseCase) reserveHeld(ctx context.Context, in ports.LifecycleInput) (bool, bool, int, error) {
	ctx, span := tracer.Start(ctx, "commit.reserve")
	defer span.End()

	snap, err := uc.queries.ReadAllocation(ctx, in.CustomerID, in.AllocationID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return true, false, 0, nil
		}
		return false, false, 0, repoError(err, "read allocation before wallet reserve")
	}

	alloc := snap.Allocation
	if alloc.Status == model.StatusCommitted || alloc.Status == model.StatusAllocated {
		return true, false, 0, nil
	}
	if alloc.Status != model.StatusHeld {
		return true, false, 0, nil
	}

	attempt, err := uc.allocationsRepo.NextWalletAttempt(ctx, alloc.CustomerID, alloc.ID)
	if err != nil {
		return false, false, 0, repoError(err, "increment wallet attempt")
	}
	if attempt == 0 {
		return true, false, 0, nil
	}

	ok, err := uc.wallet.Reserve(ctx, ports.WalletAuthorization{
		AllocationID: alloc.ID,
		CustomerID:   alloc.CustomerID,
		ProductID:    alloc.ProductID,
		Quantity:     alloc.Quantity,
		Attempt:      attempt,
	})
	if err != nil {
		return false, false, 0, err
	}
	if !ok {
		return false, false, 0, nil
	}
	return true, true, attempt, nil
}

func (uc *AllocationUseCase) recordWalletRollback(ctx context.Context, allocationID string, attempt int) {
	if uc.notices == nil || attempt < 1 {
		return
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()

	tx, err := uc.notices.BeginTx(writeCtx)
	if err != nil {
		logger.GetLogger().Error("record wallet rollback", zap.Error(err), zap.String("allocation_id", allocationID))
		return
	}
	defer tx.Rollback()

	if err := uc.notices.UpsertRollback(writeCtx, tx, allocationID, attempt, walletRollbackDelay); err != nil {
		logger.GetLogger().Error("record wallet rollback", zap.Error(err), zap.String("allocation_id", allocationID))
		return
	}
	if err := uc.notices.CommitTx(tx); err != nil {
		logger.GetLogger().Error("record wallet rollback", zap.Error(err), zap.String("allocation_id", allocationID))
	}
}

func (uc *AllocationUseCase) persistWalletDecline(ctx context.Context, in ports.LifecycleInput, hash string) (ports.Result, error) {
	tx, err := uc.allocationsRepo.BeginTx(ctx)
	if err != nil {
		return ports.Result{}, repoError(err, "begin wallet decline")
	}
	defer tx.Rollback()

	claim, err := uc.idempotencyRepo.Claim(ctx, tx, in.CustomerID, in.IdempotencyKey, hash, uc.idemTTL)
	if err != nil {
		return ports.Result{}, repoError(err, "claim idempotency key")
	}

	if !claim.Fresh {
		result, err := uc.replay(ctx, tx, claim.Record)
		if err != nil {
			return ports.Result{}, err
		}
		return uc.commitResult(tx, result)
	}

	alloc, err := uc.allocationsRepo.GetOwnedForUpdate(ctx, tx, in.CustomerID, in.AllocationID)
	if errors.Is(err, ports.ErrNotFound) {
		result, ferr := uc.finishRefusal(ctx, tx, claim.Record, in.Call, in.CustomerID,
			model.ErrAllocationNotFound, nil)
		if ferr != nil {
			return ports.Result{}, ferr
		}
		return uc.commitResult(tx, result)
	}
	if err != nil {
		return ports.Result{}, repoError(err, "lock allocation")
	}

	var result ports.Result
	switch alloc.Status {
	case model.StatusCommitted, model.StatusAllocated:
		result, err = uc.successAllocation(ctx, tx, claim.Record, alloc)
	case model.StatusHeld:
		expired, expireErr := uc.expireIfDue(ctx, tx, alloc, in.Call)
		if expireErr != nil {
			return ports.Result{}, expireErr
		}
		if expired.Status == model.StatusExpired {
			result, err = uc.refuseHeld(ctx, tx, claim.Record, in, expired.ID)
		} else {
			result, err = uc.finishRefusal(ctx, tx, claim.Record, in.Call, in.CustomerID, model.ErrWalletDeclined, map[string]string{"allocation_id": expired.ID})
		}
	default:
		result, err = uc.finishRefusal(ctx, tx, claim.Record, in.Call, in.CustomerID, model.ErrWalletDeclined, map[string]string{"allocation_id": alloc.ID})
	}
	if err != nil {
		return ports.Result{}, err
	}

	return uc.commitResult(tx, result)
}

func (uc *AllocationUseCase) transition(ctx context.Context, in ports.LifecycleInput, op, committedReason string) (ports.Result, error) {
	ctx, span := tracer.Start(ctx, op)
	defer span.End()

	hash, err := hashOf(requestIdentity{
		V:            1,
		Op:           op,
		CustomerID:   in.CustomerID,
		AllocationID: in.AllocationID,
	})
	if err != nil {
		return ports.Result{}, err
	}

	return retry(ctx, func() (ports.Result, error) {
		return uc.transitionOnce(ctx, in, op, hash, nil, committedReason)
	})
}

func (uc *AllocationUseCase) transitionOnce(ctx context.Context, in ports.LifecycleInput, op, hash string, settle *walletSettle, committedReason string) (ports.Result, error) {
	ctx, span := tracer.Start(ctx, op+".persist")
	defer span.End()

	tx, err := uc.allocationsRepo.BeginTx(ctx)
	if err != nil {
		return ports.Result{}, repoError(err, "begin allocation transition")
	}
	defer tx.Rollback()

	claim, err := uc.idempotencyRepo.Claim(ctx, tx, in.CustomerID, in.IdempotencyKey, hash, uc.idemTTL)
	if err != nil {
		return ports.Result{}, repoError(err, "claim idempotency key")
	}

	if !claim.Fresh {
		result, err := uc.replay(ctx, tx, claim.Record)
		if err != nil {
			return ports.Result{}, err
		}
		return uc.commitResult(tx, result)
	}

	alloc, err := uc.allocationsRepo.GetOwnedForUpdate(ctx, tx, in.CustomerID, in.AllocationID)
	if errors.Is(err, ports.ErrNotFound) {
		result, ferr := uc.finishRefusal(ctx, tx, claim.Record, in.Call, in.CustomerID,
			model.ErrAllocationNotFound, nil)
		if ferr != nil {
			return ports.Result{}, ferr
		}
		return uc.commitResult(tx, result)
	}
	if err != nil {
		return ports.Result{}, repoError(err, "lock allocation")
	}

	result, err := uc.applyTransition(ctx, tx, claim.Record, alloc, in, op, settle, committedReason)
	if err != nil {
		return ports.Result{}, err
	}

	return uc.commitResult(tx, result)
}

func (uc *AllocationUseCase) applyTransition(ctx context.Context, tx *gorm.DB, rec ports.IdempotencyRecord, alloc model.Allocation, in ports.LifecycleInput, op string, settle *walletSettle, committedReason string) (ports.Result, error) {
	var due bool
	if alloc.Status == model.StatusHeld {
		var err error
		due, err = uc.allocationsRepo.IsHoldDue(ctx, tx, alloc.ID)
		if err != nil {
			return ports.Result{}, repoError(err, "check hold due")
		}
	}

	switch op {
	case opCommit:
		if due {
			expired, err := uc.expireLocked(ctx, tx, alloc, in.Call)
			if err != nil {
				return ports.Result{}, err
			}
			return uc.refuseHeld(ctx, tx, rec, in, expired.ID)
		}
		return uc.commitOpen(ctx, tx, rec, alloc, in, settle)
	case opCancel:
		if due {
			expired, err := uc.expireLocked(ctx, tx, alloc, in.Call)
			if err != nil {
				return ports.Result{}, err
			}
			return uc.successAllocation(ctx, tx, rec, expired)
		}
		if alloc.Status == model.StatusCancelled || alloc.Status == model.StatusExpired {
			return uc.successAllocation(ctx, tx, rec, alloc)
		}
		return uc.cancelOpen(ctx, tx, rec, alloc, in)
	case opRelease:
		if due {
			expired, err := uc.expireLocked(ctx, tx, alloc, in.Call)
			if err != nil {
				return ports.Result{}, err
			}
			return uc.refuseHeld(ctx, tx, rec, in, expired.ID)
		}
		if alloc.Status == model.StatusReleased {
			return uc.successAllocation(ctx, tx, rec, alloc)
		}
		return uc.releaseOpen(ctx, tx, rec, alloc, in, committedReason)
	default:
		return ports.Result{}, model.ErrUnknownLifecycle
	}
}

func (uc *AllocationUseCase) refuseHeld(ctx context.Context, tx *gorm.DB, rec ports.IdempotencyRecord, in ports.LifecycleInput, allocationID string) (ports.Result, error) {
	return uc.finishRefusal(ctx, tx, rec, in.Call, in.CustomerID,
		model.ErrHoldExpired.WithArgs(allocationID),
		map[string]string{"allocation_id": allocationID})
}

func (uc *AllocationUseCase) successAllocation(ctx context.Context, tx *gorm.DB, rec ports.IdempotencyRecord, alloc model.Allocation) (ports.Result, error) {
	body, err := uc.allocationBody(ctx, tx, alloc)
	if err != nil {
		return ports.Result{}, err
	}
	if err := uc.completeIdempotency(ctx, tx, rec, 200, body, alloc.ID); err != nil {
		return ports.Result{}, err
	}
	return ports.Result{HTTPStatus: 200, Body: body, AllocationID: alloc.ID}, nil
}

func (uc *AllocationUseCase) commitOpen(ctx context.Context, tx *gorm.DB, rec ports.IdempotencyRecord, alloc model.Allocation, in ports.LifecycleInput, settle *walletSettle) (ports.Result, error) {
	prev := alloc.Status
	if prev == model.StatusHeld && settle != nil && settle.attempt > 0 && settle.attempt != alloc.WalletAttempt {
		// Another commit moved wallet_attempt while this reserve was in flight.
		settle.stale = true
		return ports.Result{}, ports.ErrBusy
	}
	if prev == model.StatusCommitted || prev == model.StatusAllocated {
		if settle != nil && settle.attempt > 0 && settle.attempt != alloc.WalletAttempt {
			settle.stale = true
		}
		return uc.successAllocation(ctx, tx, rec, alloc)
	}
	if err := alloc.Commit(); err != nil {
		return uc.finishRefusal(ctx, tx, rec, in.Call, in.CustomerID, err, map[string]string{"allocation_id": alloc.ID})
	}
	if prev == model.StatusHeld {
		if _, err := uc.poolsRepo.Lock(ctx, tx, alloc.RegionID, kindsOf(alloc.Lines)); err != nil {
			return ports.Result{}, repoError(err, "lock pools")
		}

		if err := uc.moveToAllocated(ctx, tx, alloc); err != nil {
			return ports.Result{}, err
		}
		if err := uc.allocationsRepo.Save(ctx, tx, alloc, prev); err != nil {
			return ports.Result{}, repoError(err, "save committed allocation")
		}
		if err := uc.audit(ctx, tx, alloc, model.EventCommitted, in.Call, nil); err != nil {
			return ports.Result{}, err
		}
		if settle != nil && settle.attempt > 0 && uc.notices != nil {
			if err := uc.notices.UpsertCommitted(ctx, tx, alloc.ID, settle.attempt); err != nil {
				return ports.Result{}, repoError(err, "record wallet commit")
			}
			settle.recorded = true
		}
	}
	return uc.successAllocation(ctx, tx, rec, alloc)
}

func (uc *AllocationUseCase) cancelOpen(ctx context.Context, tx *gorm.DB, rec ports.IdempotencyRecord, alloc model.Allocation, in ports.LifecycleInput) (ports.Result, error) {
	prev := alloc.Status
	if err := alloc.Cancel(); err != nil {
		return uc.finishRefusal(ctx, tx, rec, in.Call, in.CustomerID, err, map[string]string{"allocation_id": alloc.ID})
	}
	if prev == model.StatusHeld {
		if err := uc.lockCapacity(ctx, tx, alloc); err != nil {
			return ports.Result{}, err
		}
		if err := uc.releaseReserved(ctx, tx, alloc); err != nil {
			return ports.Result{}, err
		}
		if err := uc.allocationsRepo.Save(ctx, tx, alloc, prev); err != nil {
			return ports.Result{}, repoError(err, "save cancelled allocation")
		}
		if err := uc.audit(ctx, tx, alloc, model.EventCancelled, in.Call, nil); err != nil {
			return ports.Result{}, err
		}
	}
	return uc.successAllocation(ctx, tx, rec, alloc)
}

func (uc *AllocationUseCase) releaseOpen(ctx context.Context, tx *gorm.DB, rec ports.IdempotencyRecord, alloc model.Allocation, in ports.LifecycleInput, committedReason string) (ports.Result, error) {
	prev := alloc.Status
	if prev == model.StatusCommitted && committedReason == "" {
		return uc.finishRefusal(ctx, tx, rec, in.Call, in.CustomerID,
			model.ErrReleaseWhileProvisioning,
			map[string]string{"allocation_id": alloc.ID})
	}
	if prev != model.StatusCommitted && prev != model.StatusAllocated && prev != model.StatusReleased {
		return uc.finishRefusal(ctx, tx, rec, in.Call, in.CustomerID,
			model.ErrCannotRelease.WithArgs(string(prev)),
			map[string]string{"allocation_id": alloc.ID})
	}
	if err := alloc.Release(); err != nil {
		return uc.finishRefusal(ctx, tx, rec, in.Call, in.CustomerID, err, map[string]string{"allocation_id": alloc.ID})
	}
	if prev == model.StatusCommitted || prev == model.StatusAllocated {
		if err := uc.lockCapacity(ctx, tx, alloc); err != nil {
			return ports.Result{}, err
		}
		if err := uc.releaseAllocated(ctx, tx, alloc); err != nil {
			return ports.Result{}, err
		}
		if err := uc.allocationsRepo.Save(ctx, tx, alloc, prev); err != nil {
			return ports.Result{}, repoError(err, "save released allocation")
		}
		detail := map[string]string{}
		if prev == model.StatusCommitted {
			detail["reason"] = committedReason
		}
		if err := uc.audit(ctx, tx, alloc, model.EventReleased, in.Call, detail); err != nil {
			return ports.Result{}, err
		}
	}
	return uc.successAllocation(ctx, tx, rec, alloc)
}
