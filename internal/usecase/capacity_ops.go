package usecase

import (
	"context"
	"sort"

	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

func negated(lines []model.Line) []model.Line {
	out := make([]model.Line, len(lines))
	for i, line := range lines {
		out[i] = model.Line{Kind: line.Kind, Amount: -line.Amount}
	}
	return out
}

func kindsOf(lines []model.Line) []model.ResourceKind {
	kinds := make([]model.ResourceKind, len(lines))
	for i, line := range lines {
		kinds[i] = line.Kind
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i] < kinds[j] })
	return kinds
}

func (uc *AllocationUseCase) lockCapacity(ctx context.Context, tx *gorm.DB, alloc model.Allocation) error {
	if _, err := uc.customersRepo.Lock(ctx, tx, alloc.CustomerID); err != nil {
		return repoError(err, "lock customer capacity")
	}

	if _, err := uc.poolsRepo.Lock(ctx, tx, alloc.RegionID, kindsOf(alloc.Lines)); err != nil {
		return repoError(err, "lock pools")
	}

	if _, err := uc.productsRepo.LockSales(ctx, tx, alloc.ProductID); err != nil {
		return repoError(err, "lock product sales")
	}

	return nil
}

func (uc *AllocationUseCase) reserveAll(ctx context.Context, tx *gorm.DB, alloc model.Allocation, product model.Product) error {
	if err := uc.poolsRepo.AddReserved(ctx, tx, alloc.RegionID, alloc.Lines); err != nil {
		return repoError(err, "reserve pool capacity")
	}

	if err := uc.customersRepo.AddResourceUsage(ctx, tx, alloc.CustomerID, alloc.RegionID, alloc.Lines); err != nil {
		return repoError(err, "add resource usage")
	}

	if err := uc.customersRepo.AddProductUsage(ctx, tx, alloc.CustomerID, product.ID, alloc.Quantity); err != nil {
		return repoError(err, "add product usage")
	}

	if err := uc.productsRepo.AddSales(ctx, tx, product.ID, alloc.Quantity, product.SalesLimit); err != nil {
		return repoError(err, "add product sales")
	}

	return nil
}

func (uc *AllocationUseCase) releaseReserved(ctx context.Context, tx *gorm.DB, alloc model.Allocation) error {
	if err := uc.poolsRepo.AddReserved(ctx, tx, alloc.RegionID, negated(alloc.Lines)); err != nil {
		return repoError(err, "release reserved pool capacity")
	}

	return uc.releaseUsage(ctx, tx, alloc)
}

func (uc *AllocationUseCase) releaseAllocated(ctx context.Context, tx *gorm.DB, alloc model.Allocation) error {
	if err := uc.poolsRepo.AddAllocated(ctx, tx, alloc.RegionID, negated(alloc.Lines)); err != nil {
		return repoError(err, "release allocated pool capacity")
	}

	return uc.releaseUsage(ctx, tx, alloc)
}

func (uc *AllocationUseCase) moveToAllocated(ctx context.Context, tx *gorm.DB, alloc model.Allocation) error {
	if err := uc.poolsRepo.MoveReservedToAllocated(ctx, tx, alloc.RegionID, alloc.Lines); err != nil {
		return repoError(err, "move reserved capacity to allocated")
	}

	return nil
}

func (uc *AllocationUseCase) releaseUsage(ctx context.Context, tx *gorm.DB, alloc model.Allocation) error {

	// Quota limits apply only when increasing usage.
	// Releasing existing capacity must remain possible
	// even if the customer's quota has been reduced.

	if err := uc.customersRepo.AddResourceUsage(ctx, tx, alloc.CustomerID, alloc.RegionID, negated(alloc.Lines)); err != nil {
		return repoError(err, "release resource usage")
	}

	if err := uc.customersRepo.AddProductUsage(
		ctx,
		tx,
		alloc.CustomerID,
		alloc.ProductID,
		-alloc.Quantity,
	); err != nil {
		return repoError(err, "release product usage")
	}

	if err := uc.productsRepo.AddSales(
		ctx,
		tx,
		alloc.ProductID,
		-alloc.Quantity,
		nil,
	); err != nil {
		return repoError(err, "release product sales")
	}

	return nil
}

func (uc *AllocationUseCase) expireIfDue(ctx context.Context, tx *gorm.DB, alloc model.Allocation, call ports.Call) (model.Allocation, error) {
	if alloc.Status != model.StatusHeld {
		return alloc, nil
	}

	due, err := uc.allocationsRepo.IsHoldDue(ctx, tx, alloc.ID)
	if err != nil {
		return model.Allocation{}, repoError(err, "check hold due")
	}

	if !due {
		return alloc, nil
	}

	return uc.expireLocked(ctx, tx, alloc, call)
}

func (uc *AllocationUseCase) expireLocked(ctx context.Context, tx *gorm.DB,
	alloc model.Allocation, call ports.Call) (model.Allocation, error) {

	previous := alloc.Status

	if err := alloc.Expire(); err != nil {
		return model.Allocation{}, err
	}

	if err := uc.lockCapacity(
		ctx,
		tx,
		alloc,
	); err != nil {
		return model.Allocation{}, err
	}

	if err := uc.releaseReserved(
		ctx,
		tx,
		alloc,
	); err != nil {
		return model.Allocation{}, err
	}

	if err := uc.allocationsRepo.Save(
		ctx,
		tx,
		alloc,
		previous,
	); err != nil {
		return model.Allocation{}, repoError(err, "save expired allocation")
	}

	if err := uc.audit(
		ctx,
		tx,
		alloc,
		model.EventExpired,
		call,
		map[string]string{
			"reason": "hold_expired",
		},
	); err != nil {
		return model.Allocation{}, err
	}

	return alloc, nil
}
