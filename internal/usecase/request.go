package usecase

import (
	"context"
	"errors"
	"strconv"

	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/capacity"
	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

func (uc *AllocationUseCase) RequestCapacity(ctx context.Context, in ports.ReserveInput) (res ports.Result, err error) {
	defer func() { uc.recordAllocation(ctx, "create", res, err) }()

	return retry(ctx, func() (ports.Result, error) {
		return uc.requestOnce(ctx, in)
	})
}

func (uc *AllocationUseCase) requestOnce(ctx context.Context, in ports.ReserveInput) (ports.Result, error) {
	ctx, span := tracer.Start(ctx, "reserve")
	defer span.End()

	hash, err := hashOf(requestIdentity{
		V:               1,
		Op:              "reserve",
		CustomerID:      in.CustomerID,
		ProductID:       in.ProductID,
		Quantity:        in.Quantity,
		ClientRequestID: in.ClientRequestID,
		Metadata:        in.Metadata,
	})
	if err != nil {
		return ports.Result{}, err
	}

	tx, err := uc.allocationsRepo.BeginTx(ctx)
	if err != nil {
		return ports.Result{}, repoError(err, "begin reserve")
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

	existing, err := uc.allocationsRepo.FindByClientRequest(ctx, tx, in.CustomerID, in.ClientRequestID)
	if err == nil {
		result, err := uc.replayExistingRequest(ctx, tx, claim.Record, existing, in)
		if err != nil {
			return ports.Result{}, err
		}
		return uc.commitResult(tx, result)
	}
	if !errors.Is(err, ports.ErrNotFound) {
		return ports.Result{}, repoError(err, "find allocation by client request")
	}

	result, err := uc.reserveNew(ctx, tx, claim.Record, in)
	if err != nil {
		if _, ok := model.ClientError(err); !ok {
			return ports.Result{}, err
		}

		result, err = uc.finishRefusal(ctx, tx, claim.Record, in.Call, in.CustomerID, err, map[string]string{
			"product_id":        in.ProductID,
			"client_request_id": in.ClientRequestID,
		})
		if err != nil {
			return ports.Result{}, err
		}
	}

	return uc.commitResult(tx, result)
}

func (uc *AllocationUseCase) replayExistingRequest(
	ctx context.Context,
	tx *gorm.DB,
	rec ports.IdempotencyRecord,
	existing model.Allocation,
	in ports.ReserveInput,
) (ports.Result, error) {
	if !existing.SameIntent(in.ProductID, in.Quantity, in.Metadata) {
		return uc.finishRefusal(ctx, tx, rec, in.Call, in.CustomerID,
			model.ErrClientRequestConflict,
			map[string]string{"client_request_id": in.ClientRequestID, "product_id": in.ProductID})
	}

	if existing.Status == model.StatusHeld {
		var err error
		existing, err = uc.expireIfDue(ctx, tx, existing, in.Call)
		if err != nil {
			return ports.Result{}, err
		}
	}

	body, err := uc.allocationBody(ctx, tx, existing)
	if err != nil {
		return ports.Result{}, err
	}

	if err := uc.completeIdempotency(ctx, tx, rec, 200, body, existing.ID); err != nil {
		return ports.Result{}, err
	}

	return ports.Result{HTTPStatus: 200, Body: body, AllocationID: existing.ID, Replayed: true}, nil
}

func (uc *AllocationUseCase) reserveNew(ctx context.Context, tx *gorm.DB, rec ports.IdempotencyRecord, in ports.ReserveInput) (ports.Result, error) {
	ctx, span := tracer.Start(ctx, "reserve.capacity")
	defer span.End()

	if _, err := uc.customersRepo.Lock(ctx, tx, in.CustomerID); err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return ports.Result{}, model.ErrCustomerNotFound
		}
		return ports.Result{}, repoError(err, "lock customer")
	}

	// Recheck after acquiring the customer lock.
	exists, err := uc.allocationsRepo.ExistsByClientRequest(ctx, tx, in.CustomerID, in.ClientRequestID)
	if err != nil {
		return ports.Result{}, repoError(err, "check client request")
	}
	if exists {
		return ports.Result{}, ports.ErrClientRequestTaken
	}

	product, err := uc.productsRepo.GetWithTx(ctx, tx, in.ProductID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return ports.Result{}, model.ErrProductNotFound
		}
		return ports.Result{}, repoError(err, "get product")
	}

	lines, derr := product.LinesFor(in.Quantity)
	if derr != nil {
		return ports.Result{}, derr
	}

	pools, err := uc.poolsRepo.Lock(ctx, tx, product.RegionID, kindsOf(lines))
	if err != nil {
		return ports.Result{}, repoError(err, "lock pools")
	}

	sales, err := uc.productsRepo.LockSales(ctx, tx, product.ID)
	if err != nil {
		return ports.Result{}, repoError(err, "lock product sales")
	}

	// Refresh mutable product policy under the sales lock.
	// Region and resource requirements are immutable,
	// so the previously acquired pool locks remain valid.
	product, err = uc.productsRepo.GetWithTx(ctx, tx, in.ProductID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return ports.Result{}, model.ErrProductNotFound
		}
		return ports.Result{}, repoError(err, "get product")
	}

	customerCapacity, err := uc.customersRepo.Capacity(ctx, tx, in.CustomerID, product.RegionID, product.ID)
	if err != nil {
		return ports.Result{}, repoError(err, "read customer capacity")
	}

	if derr := (capacity.Policy{}).Evaluate(product, in.Quantity, pools, customerCapacity.Contract, capacity.Usage{
		ResourceUsed: customerCapacity.ResourceUsed,
		ProductUsed:  customerCapacity.ProductUsed,
		SalesUsed:    sales,
	}); derr != nil {
		return ports.Result{}, derr
	}

	alloc := model.Allocation{
		CustomerID:      in.CustomerID,
		ProductID:       product.ID,
		RegionID:        product.RegionID,
		Quantity:        in.Quantity,
		Status:          model.StatusHeld,
		ClientRequestID: in.ClientRequestID,
		Lines:           lines,
		Metadata:        in.Metadata,
	}

	if err := uc.reserveAll(ctx, tx, alloc, product); err != nil {
		return ports.Result{}, err
	}

	alloc, err = uc.allocationsRepo.InsertHeld(ctx, tx, alloc, uc.holdTTL(product))
	if err != nil {
		return ports.Result{}, repoError(err, "insert held allocation")
	}

	if err := uc.audit(ctx, tx, alloc, model.EventHeld, in.Call, map[string]string{
		"product_id":        product.ID,
		"quantity":          strconv.Itoa(in.Quantity),
		"client_request_id": in.ClientRequestID,
	}); err != nil {
		return ports.Result{}, err
	}

	body, err := allocationBodyBytes(alloc, product.Code)
	if err != nil {
		return ports.Result{}, err
	}

	if err := uc.completeIdempotency(ctx, tx, rec, 201, body, alloc.ID); err != nil {
		return ports.Result{}, err
	}

	return ports.Result{HTTPStatus: 201, Body: body, AllocationID: alloc.ID}, nil
}

func (uc *AllocationUseCase) replay(ctx context.Context, tx *gorm.DB, rec ports.IdempotencyRecord) (ports.Result, error) {
	if rec.HTTPStatus >= 400 || rec.AllocationID == "" {
		return ports.Result{HTTPStatus: rec.HTTPStatus, Body: append([]byte(nil), rec.Body...), Replayed: true}, nil
	}

	alloc, err := uc.allocationsRepo.GetForUpdate(ctx, tx, rec.AllocationID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return ports.Result{HTTPStatus: rec.HTTPStatus, Body: append([]byte(nil), rec.Body...), Replayed: true}, nil
		}
		return ports.Result{}, repoError(err, "get allocation for replay")
	}

	if alloc.Status == model.StatusHeld {
		alloc, err = uc.expireIfDue(ctx, tx, alloc, ports.Call{Actor: "system:replay"})
		if err != nil {
			return ports.Result{}, err
		}
	}

	body, err := uc.allocationBody(ctx, tx, alloc)
	if err != nil {
		return ports.Result{}, err
	}

	return ports.Result{HTTPStatus: 200, Body: body, AllocationID: alloc.ID, Replayed: true}, nil
}

func (uc *AllocationUseCase) commitResult(tx *gorm.DB, result ports.Result) (ports.Result, error) {
	if err := uc.allocationsRepo.CommitTx(tx); err != nil {
		return ports.Result{}, repoError(err, "commit allocation result")
	}
	return result, nil
}
