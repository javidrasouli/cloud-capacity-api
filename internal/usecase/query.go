package usecase

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/javidrasouli/cloud-capacity-api/internal/capacity"
	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

func (uc *AllocationUseCase) Capacity(ctx context.Context, customerID, regionID, productID string, pages ...ports.CapacityPageOptions) (ports.CapacityReport, error) {
	ctx, span := tracer.Start(ctx, "capacity")
	defer span.End()

	var page ports.CapacityPageOptions
	if len(pages) == 1 {
		page = pages[0]
	}

	filter := ports.CapacityFilter{CustomerID: customerID, RegionID: regionID, ProductID: productID, Limit: page.Limit + 1}
	if page.Cursor != "" {
		cursor, err := decodeCapacityCursor(page.Cursor)
		if err != nil || cursor.CustomerID != customerID || cursor.RegionID != regionID || cursor.ProductID != productID {
			return ports.CapacityReport{}, model.ErrInvalidCapacityCursor
		}
		filter.After = cursor.After
	}

	snapshot, err := uc.capacity.ReadCapacitySnapshot(ctx, filter)
	if err != nil {
		return ports.CapacityReport{}, repoError(notFound(err, model.ErrCustomerNotFound), "read capacity snapshot")
	}

	report := ports.CapacityReport{CustomerID: customerID, RegionID: regionID, Products: []ports.ProductCapacity{}}
	if len(snapshot.Products) > page.Limit {
		last := snapshot.Products[page.Limit-1].Product
		report.NextCursor = encodeCapacityCursor(capacityCursor{
			Version:    1,
			CustomerID: customerID,
			RegionID:   regionID,
			ProductID:  productID,
			After:      ports.CapacityPosition{RegionID: last.RegionID, Code: last.Code, ProductID: last.ID},
		})
		snapshot.Products = snapshot.Products[:page.Limit]
	}

	for _, row := range snapshot.Products {
		if err := ctx.Err(); err != nil {
			return ports.CapacityReport{}, err
		}

		usage := capacity.Usage{
			SalesUsed:    row.SalesUsed,
			ProductUsed:  row.ProductUsed,
			ResourceUsed: snapshot.ResourceUsage[row.Product.RegionID],
		}
		report.Products = append(report.Products, uc.productCapacity(
			row.Product,
			snapshot.Pools[row.Product.RegionID],
			snapshot.Contract,
			usage,
			customerID != "",
		))
	}

	return report, nil
}

type capacityCursor struct {
	Version                         int
	CustomerID, RegionID, ProductID string
	After                           ports.CapacityPosition
}

func encodeCapacityCursor(cursor capacityCursor) string {
	raw, _ := json.Marshal(cursor)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCapacityCursor(value string) (capacityCursor, error) {
	var cursor capacityCursor
	if len(value) > 4096 {
		return cursor, errors.New("cursor too long")
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return cursor, err
	}
	if err := json.Unmarshal(raw, &cursor); err != nil {
		return cursor, err
	}
	if cursor.Version != 1 || cursor.After.RegionID == "" || cursor.After.Code == "" || cursor.After.ProductID == "" {
		return cursor, errors.New("invalid cursor position")
	}
	return cursor, nil
}

func (uc *AllocationUseCase) productCapacity(product model.Product, byKind map[model.ResourceKind]model.Pool, contract model.Contract, usage capacity.Usage, apply bool) ports.ProductCapacity {
	offer := capacity.Policy{}.Sellable(product, byKind, contract, usage, apply)
	ttl := uc.holdTTL(product)
	secs := int64(ttl / time.Second)
	if secs < 1 && ttl > 0 {
		secs = 1
	}
	item := ports.ProductCapacity{
		ProductID:         product.ID,
		Code:              product.Code,
		Name:              product.Name,
		RegionID:          product.RegionID,
		Active:            product.Active,
		HoldTTLSeconds:    secs,
		SalesLimit:        product.SalesLimit,
		SalesUsed:         usage.SalesUsed,
		SellableInstances: offer.Sellable,
		LimitingFactor:    offer.LimitingFactor,
		Resources:         make([]ports.ResourceCapacity, len(offer.Resources)),
	}
	if apply {
		if limit, ok := contract.ProductLimit(product.ID); ok {
			item.ContractProductLimit = &limit
			used := usage.ProductUsed
			item.ContractProductUsed = &used
		}
	}
	for i, row := range offer.Resources {
		rc := ports.ResourceCapacity{
			Kind:          string(row.Kind),
			Mode:          string(row.Mode),
			Unit:          row.Unit,
			Quantum:       row.Quantum,
			PerInstance:   row.PerInstance,
			PoolTotal:     row.PoolTotal,
			PoolAvailable: row.PoolAvailable,
		}
		if row.ContractConfigured {
			limit, used, remaining := row.ContractLimit, row.ContractUsed, row.ContractRemaining
			rc.ContractLimit = &limit
			rc.ContractUsed = &used
			rc.ContractRemaining = &remaining
		}
		item.Resources[i] = rc
	}
	return item
}

func (uc *AllocationUseCase) expireOwnedAllocation(
	ctx context.Context,
	customerID, allocationID string,
) (model.Allocation, error) {

	return retry(ctx, func() (model.Allocation, error) {
		var alloc model.Allocation
		tx, err := uc.allocationsRepo.BeginTx(ctx)
		if err != nil {
			return model.Allocation{}, repoError(err, "begin expire owned allocation")
		}
		defer tx.Rollback()

		alloc, err = uc.allocationsRepo.GetOwnedForUpdate(ctx, tx, customerID, allocationID)
		if err != nil {
			return model.Allocation{}, repoError(notFound(err, model.ErrAllocationNotFound), "lock owned allocation")
		}

		alloc, err = uc.expireIfDue(ctx, tx, alloc, ports.Call{Actor: "system:read"})
		if err != nil {
			return model.Allocation{}, err
		}
		if err := uc.allocationsRepo.CommitTx(tx); err != nil {
			return model.Allocation{}, repoError(err, "commit expire owned allocation")
		}
		return alloc, nil
	})
}

func (uc *AllocationUseCase) resolveAllocationSnapshot(
	ctx context.Context,
	customerID string,
	snapshot ports.AllocationSnapshot,
) (ports.AllocationSnapshot, error) {
	if !snapshot.HoldDue {
		return snapshot, nil
	}

	alloc, err := uc.expireOwnedAllocation(ctx, customerID, snapshot.Allocation.ID)
	if err != nil {
		return ports.AllocationSnapshot{}, err
	}
	snapshot.Allocation = alloc
	snapshot.HoldDue = false

	return snapshot, nil
}

func (uc *AllocationUseCase) GetAllocation(
	ctx context.Context,
	customerID, allocationID string,
) (ports.AllocationSnapshot, error) {
	ctx, span := tracer.Start(ctx, "allocation.get")
	defer span.End()

	snapshot, err := uc.queries.ReadAllocation(ctx, customerID, allocationID)
	if err != nil {
		return ports.AllocationSnapshot{}, repoError(notFound(err, model.ErrAllocationNotFound), "read allocation")
	}

	return uc.resolveAllocationSnapshot(ctx, customerID, snapshot)
}

func (uc *AllocationUseCase) GetByClientRequest(ctx context.Context, customerID, clientRequestID string) (ports.AllocationSnapshot, error) {
	ctx, span := tracer.Start(ctx, "allocation.byClientRequest")
	defer span.End()

	snapshot, err := uc.queries.ReadAllocationByClientRequest(ctx, customerID, clientRequestID)
	if err != nil {
		return ports.AllocationSnapshot{}, repoError(notFound(err, model.ErrAllocationNotFound), "read allocation by client request")
	}

	return uc.resolveAllocationSnapshot(ctx, customerID, snapshot)
}

// ListAllocations returns stored rows. A due hold stays held until the sweeper
// or a single-allocation read expires it.
func (uc *AllocationUseCase) ListAllocations(ctx context.Context, customerID, status, cursor string, limit int) (ports.AllocationList, error) {
	ctx, span := tracer.Start(ctx, "allocation.list")
	defer span.End()

	var st model.Status
	if status != "" {
		st = model.Status(status)
	}

	filter := ports.AllocationFilter{CustomerID: customerID, Status: st, Limit: limit + 1}
	if cursor != "" {
		position, err := decodeAllocationHistoryCursor(cursor)
		if err != nil || position.CustomerID != customerID || position.Status != st {
			return ports.AllocationList{}, model.ErrInvalidCursor
		}
		filter.HasCursor = true
		filter.CursorTime = position.CreatedAt
		filter.CursorID = position.AllocationID
	}

	snapshots, err := uc.queries.ReadAllocationList(ctx, filter)
	if err != nil {
		return ports.AllocationList{}, repoError(notFound(err, model.ErrCustomerNotFound), "list allocations")
	}

	page := ports.AllocationList{Items: make([]ports.AllocationSnapshot, 0, min(len(snapshots), limit))}
	if len(snapshots) > limit {
		last := snapshots[limit-1].Allocation
		page.NextCursor = encodeAllocationHistoryCursor(allocationHistoryCursor{
			Version:      1,
			CustomerID:   customerID,
			Status:       st,
			CreatedAt:    last.CreatedAt,
			AllocationID: last.ID,
		})
		snapshots = snapshots[:limit]
	}

	for _, snapshot := range snapshots {
		if err := ctx.Err(); err != nil {
			return ports.AllocationList{}, err
		}
		page.Items = append(page.Items, snapshot)
	}

	return page, nil
}

func (uc *AllocationUseCase) ListEvents(ctx context.Context, customerID, allocationID string) ([]model.AuditEvent, error) {
	ctx, span := tracer.Start(ctx, "allocation.events")
	defer span.End()

	if _, err := uc.queries.ReadAllocation(ctx, customerID, allocationID); err != nil {
		return nil, repoError(notFound(err, model.ErrAllocationNotFound), "read allocation")
	}

	events, err := uc.auditRepo.ListByAllocation(ctx, allocationID)
	if err != nil {
		return nil, repoError(err, "list allocation events")
	}

	return events, nil
}

type allocationHistoryCursor struct {
	Version      int          `json:"version"`
	CustomerID   string       `json:"customer_id"`
	Status       model.Status `json:"status,omitempty"`
	CreatedAt    time.Time    `json:"created_at"`
	AllocationID string       `json:"allocation_id"`
}

func encodeAllocationHistoryCursor(cursor allocationHistoryCursor) string {
	raw, _ := json.Marshal(cursor)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeAllocationHistoryCursor(value string) (allocationHistoryCursor, error) {
	var cursor allocationHistoryCursor
	if len(value) > 4096 {
		return cursor, errors.New("cursor too long")
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return cursor, err
	}
	if err := json.Unmarshal(raw, &cursor); err != nil {
		return cursor, err
	}
	if cursor.Version != 1 || cursor.CreatedAt.IsZero() || cursor.CustomerID == "" || cursor.AllocationID == "" {
		return cursor, errors.New("invalid cursor")
	}

	return cursor, nil
}
