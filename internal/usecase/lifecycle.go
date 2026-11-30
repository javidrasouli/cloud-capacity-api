package usecase

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

const (
	opCommit  = "commit"
	opCancel  = "cancel"
	opRelease = "release"

	actorReconciliation = "reconciliation-worker"
	actorProvisionFail  = "provisioning-recovery"
)

func (uc *AllocationUseCase) Commit(ctx context.Context, in ports.LifecycleInput) (ports.Result, error) {
	return uc.commit(ctx, in)
}

func (uc *AllocationUseCase) Cancel(ctx context.Context, in ports.LifecycleInput) (ports.Result, error) {
	return uc.transition(ctx, in, opCancel)
}

func (uc *AllocationUseCase) Release(ctx context.Context, in ports.LifecycleInput) (ports.Result, error) {
	return uc.transition(ctx, in, opRelease)
}

func (uc *AllocationUseCase) commit(ctx context.Context, in ports.LifecycleInput) (ports.Result, error) {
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
				return uc.transitionOnce(ctx, in, opCommit, hash)
			})
		}
	} else if !errors.Is(err, ports.ErrNotFound) {
		return ports.Result{}, repoError(err, "read idempotency record")
	}

	approved, werr := uc.authorizeHeld(ctx, in)
	if werr != nil {
		if errors.Is(werr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return ports.Result{}, context.DeadlineExceeded
		}
		if errors.Is(werr, ports.ErrDependencyUnavailable) {
			return ports.Result{}, werr
		}
		return ports.Result{}, fmt.Errorf("%w: authorize wallet: %v", ports.ErrDependencyUnavailable, werr)
	}
	if !approved {
		return retry(ctx, func() (ports.Result, error) {
			return uc.persistWalletDecline(ctx, in, hash)
		})
	}

	return retry(ctx, func() (ports.Result, error) {
		return uc.transitionOnce(ctx, in, opCommit, hash)
	})
}

func (uc *AllocationUseCase) authorizeHeld(ctx context.Context, in ports.LifecycleInput) (bool, error) {
	snap, err := uc.queries.ReadAllocation(ctx, in.CustomerID, in.AllocationID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return true, nil
		}
		return false, repoError(err, "read allocation before wallet check")
	}
	alloc := snap.Allocation
	if alloc.Status == model.StatusCommitted || alloc.Status == model.StatusAllocated {
		return true, nil
	}
	if alloc.Status != model.StatusHeld {
		return true, nil
	}
	return uc.wallet.Authorize(ctx, ports.WalletAuthorization{
		AllocationID: alloc.ID,
		CustomerID:   alloc.CustomerID,
		ProductID:    alloc.ProductID,
		Quantity:     alloc.Quantity,
	})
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

func (uc *AllocationUseCase) transition(ctx context.Context, in ports.LifecycleInput, op string) (ports.Result, error) {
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
		return uc.transitionOnce(ctx, in, op, hash)
	})
}

func (uc *AllocationUseCase) transitionOnce(ctx context.Context, in ports.LifecycleInput, op, hash string) (ports.Result, error) {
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

	result, err := uc.applyTransition(ctx, tx, claim.Record, alloc, in, op)
	if err != nil {
		return ports.Result{}, err
	}

	return uc.commitResult(tx, result)
}

func (uc *AllocationUseCase) applyTransition(ctx context.Context, tx *gorm.DB, rec ports.IdempotencyRecord, alloc model.Allocation, in ports.LifecycleInput, op string) (ports.Result, error) {
	due, err := uc.allocationsRepo.IsHoldDue(ctx, tx, alloc.ID)
	if err != nil {
		return ports.Result{}, repoError(err, "check hold due")
	}
	if alloc.Status != model.StatusHeld {
		due = false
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
		return uc.commitOpen(ctx, tx, rec, alloc, in)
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
		return uc.releaseOpen(ctx, tx, rec, alloc, in)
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

func (uc *AllocationUseCase) commitOpen(ctx context.Context, tx *gorm.DB, rec ports.IdempotencyRecord, alloc model.Allocation, in ports.LifecycleInput) (ports.Result, error) {
	prev := alloc.Status
	if prev == model.StatusCommitted || prev == model.StatusAllocated {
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

func (uc *AllocationUseCase) releaseOpen(ctx context.Context, tx *gorm.DB, rec ports.IdempotencyRecord, alloc model.Allocation, in ports.LifecycleInput) (ports.Result, error) {
	prev := alloc.Status
	if prev == model.StatusCommitted && !allowsCommittedRelease(in.Call.Actor) {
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
			detail["reason"] = "confirmed_external_absence"
		}
		if err := uc.audit(ctx, tx, alloc, model.EventReleased, in.Call, detail); err != nil {
			return ports.Result{}, err
		}
	}
	return uc.successAllocation(ctx, tx, rec, alloc)
}

func allowsCommittedRelease(actor string) bool {
	return actor == actorReconciliation || actor == actorProvisionFail
}
