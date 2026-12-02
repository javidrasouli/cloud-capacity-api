package ports

import (
	"context"
	"time"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
)

type Allocations interface {
	Capacity(ctx context.Context, customerID, regionID, productID string, page ...CapacityPageOptions) (CapacityReport, error)
	RequestCapacity(ctx context.Context, input ReserveInput) (Result, error)
	GetAllocation(ctx context.Context, customerID, allocationID string) (AllocationSnapshot, error)
	ListEvents(ctx context.Context, customerID, allocationID string) ([]model.AuditEvent, error)
	Commit(ctx context.Context, input LifecycleInput) (Result, error)
	Cancel(ctx context.Context, input LifecycleInput) (Result, error)
	Release(ctx context.Context, input LifecycleInput) (Result, error)
	ListAllocations(ctx context.Context, customerID, status, cursor string, limit int) (AllocationList, error)
	GetByClientRequest(ctx context.Context, customerID, clientRequestID string) (AllocationSnapshot, error)
}

type AllocationList struct {
	Items      []AllocationSnapshot
	NextCursor string
}

type Administration interface {
	CreateRegion(ctx context.Context, region model.Region) (model.Region, error)
	ListRegions(ctx context.Context) ([]model.Region, error)
	CreatePool(ctx context.Context, pool model.Pool) (model.Pool, error)
	ListPools(ctx context.Context, regionID string) ([]model.Pool, error)
	UpdatePoolTotal(ctx context.Context, regionID string, kind model.ResourceKind, total int64) (model.Pool, error)
	CreateProduct(ctx context.Context, product model.Product) (model.Product, error)
	ListProducts(ctx context.Context, regionID string) ([]model.Product, error)
	UpdateProduct(ctx context.Context, id string, update ProductUpdate) (model.Product, error)
	CreateCustomer(ctx context.Context, customer model.Customer) (model.Customer, error)
	ListCustomers(ctx context.Context) ([]CustomerWithResources, error)
	GetCustomer(ctx context.Context, id string) (model.Customer, model.Contract, error)
	PutContract(ctx context.Context, contract model.Contract) (model.Contract, error)
	Sweep(ctx context.Context, limit int) (int, error)
	Release(ctx context.Context, in LifecycleInput) (Result, error)
}

type Readiness interface {
	Ready(ctx context.Context) error
}

type Sweeper interface {
	Sweep(ctx context.Context, limit int) (int, error)
}

type HoldExpirer interface {
	ExpireDueHold(ctx context.Context, id string) (bool, error)
}

// AllocationReleaser releases capacity after a worker has confirmed the external resource is gone.
type AllocationReleaser interface {
	ReleaseMissing(ctx context.Context, in LifecycleInput) (Result, error)
}

// ActorReconciliation releases a committed allocation after lookup reports it missing.
const ActorReconciliation = "reconciliation-worker"

type Call struct {
	Actor     string
	RequestID string
	Lang      string
}

// Result is a mutation outcome whose bytes are safe to replay.
// A nil Go error with a 4xx HTTPStatus is a committed business refusal.
type Result struct {
	HTTPStatus   int
	Body         []byte
	AllocationID string
	Replayed     bool
}

type ReserveInput struct {
	CustomerID      string
	ProductID       string
	Quantity        int
	ClientRequestID string
	IdempotencyKey  string
	Metadata        map[string]string
	Call            Call
}

type LifecycleInput struct {
	AllocationID   string
	CustomerID     string
	IdempotencyKey string
	Call           Call
}

type ProductUpdate struct {
	Active        *bool
	HoldTTL       *time.Duration
	SalesLimitSet bool
	SalesLimit    *int
}

type CapacityReport struct {
	NextCursor string            `json:"next_cursor,omitempty"`
	CustomerID string            `json:"customer_id,omitempty"`
	RegionID   string            `json:"region_id,omitempty"`
	Products   []ProductCapacity `json:"products"`
}

type ProductCapacity struct {
	ProductID            string             `json:"product_id"`
	Code                 string             `json:"code"`
	Name                 string             `json:"name"`
	RegionID             string             `json:"region_id"`
	Active               bool               `json:"active"`
	HoldTTLSeconds       int64              `json:"hold_ttl_seconds"`
	SalesLimit           *int               `json:"sales_limit"`
	SalesUsed            int                `json:"sales_used"`
	ContractProductLimit *int               `json:"contract_product_limit,omitempty"`
	ContractProductUsed  *int               `json:"contract_product_used,omitempty"`
	SellableInstances    int                `json:"sellable_instances"`
	LimitingFactor       string             `json:"limiting_factor"`
	Resources            []ResourceCapacity `json:"resources"`
}

type ResourceCapacity struct {
	Kind              string `json:"kind"`
	Mode              string `json:"mode"`
	Unit              string `json:"unit"`
	Quantum           int64  `json:"quantum"`
	PerInstance       int64  `json:"per_instance"`
	PoolTotal         int64  `json:"pool_total"`
	PoolAvailable     int64  `json:"pool_available"`
	ContractLimit     *int64 `json:"contract_limit,omitempty"`
	ContractUsed      *int64 `json:"contract_used,omitempty"`
	ContractRemaining *int64 `json:"contract_remaining,omitempty"`
}
