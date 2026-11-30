package usecase

import (
	"context"
	"errors"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

func (uc *AllocationUseCase) ExpireDueHold(ctx context.Context, id string) (bool, error) {
	return retry(ctx, func() (bool, error) {
		return uc.expireByIDOnce(ctx, id, ports.Call{Actor: "system:sweeper"})
	})
}

func (uc *AllocationUseCase) expireByIDOnce(ctx context.Context, id string, call ports.Call) (bool, error) {
	ctx, span := tracer.Start(ctx, "sweep.expire")
	defer span.End()

	var expired bool
	tx, err := uc.allocationsRepo.BeginTx(ctx)
	if err != nil {
		return false, repoError(err, "begin expire hold")
	}
	defer tx.Rollback()

	alloc, err := uc.allocationsRepo.GetForUpdate(ctx, tx, id)
	if errors.Is(err, ports.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, repoError(err, "get allocation to expire")
	}
	if alloc.Status != model.StatusHeld {
		return false, nil
	}
	due, err := uc.allocationsRepo.IsHoldDue(ctx, tx, id)
	if err != nil {
		return false, repoError(err, "check hold due")
	}
	if !due {
		return false, nil
	}
	alloc, err = uc.expireLocked(ctx, tx, alloc, call)
	if err != nil {
		return false, err
	}
	expired = alloc.Status == model.StatusExpired
	if err := uc.allocationsRepo.CommitTx(tx); err != nil {
		return false, repoError(err, "commit expire hold")
	}
	return expired, nil
}
