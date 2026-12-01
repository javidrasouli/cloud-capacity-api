package ports

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
)

var ErrNotFound = errors.New("not found")

// ErrClientRequestTaken is returned when a concurrent transaction inserted
// the same customer client_request_id first. The use case retries once.
var ErrClientRequestTaken = errors.New("client request id taken")

var ErrBusy = errors.New("busy")

var ErrRetryableTx = errors.New(
	"retryable transaction error",
)

// ErrDependencyUnavailable means an external commit dependency could not be
// reached or kept returning a transient response after bounded retries.
var ErrDependencyUnavailable = errors.New("external dependency unavailable")

type WalletAuthorization struct {
	AllocationID string `json:"allocation_id"`
	CustomerID   string `json:"customer_id"`
	ProductID    string `json:"product_id"`
	Quantity     int    `json:"quantity"`
	Attempt      int    `json:"attempt"`
}

const (
	WalletOutcomeCommitted  = "committed"
	WalletOutcomeRolledBack = "rolled_back"
)

// WalletAuthorizer reserves a charge for a held allocation. It does not settle
// or release; that outcome is stored and delivered separately.
type WalletAuthorizer interface {
	Reserve(context.Context, WalletAuthorization) (bool, error)
}

// WalletOutcome tells the wallet to settle or release one reservation attempt.
type WalletOutcome struct {
	AllocationID string `json:"allocation_id"`
	Outcome      string `json:"outcome"`
	Attempt      int    `json:"attempt"`
}

// WalletNotifier delivers one stored commit outcome. The caller retries until
// this succeeds. A 2xx response means the outcome was applied or already applied.
type WalletNotifier interface {
	Notify(context.Context, WalletOutcome) error
}

// DueWalletNotice is one undelivered wallet outcome joined to its allocation.
type DueWalletNotice struct {
	AllocationID  string
	Outcome       string
	Attempt       int
	Attempts      int
	Status        model.Status
	WalletAttempt int
}

// WalletNoticeRepository stores commit outcomes in the same database as the
// allocation so delivery can wait until the wallet is up.
type WalletNoticeRepository interface {
	BeginTx(ctx context.Context) (*gorm.DB, error)
	CommitTx(tx *gorm.DB) error
	UpsertCommitted(ctx context.Context, tx *gorm.DB, allocationID string, attempt int) error
	UpsertRollback(ctx context.Context, tx *gorm.DB, allocationID string, attempt int, delay time.Duration) error
	ListDue(ctx context.Context, limit int) ([]DueWalletNotice, error)
	MarkDelivered(ctx context.Context, allocationID, outcome string, attempt int) error
	Defer(ctx context.Context, allocationID, outcome string, attempt, attempts int, deliverAt time.Time) error
	PromoteCommitted(ctx context.Context, allocationID string, attempt int) error
}

type ProvisionRequest struct {
	AllocationID string       `json:"allocation_id"`
	CustomerID   string       `json:"customer_id"`
	ProductID    string       `json:"product_id"`
	RegionID     string       `json:"region_id"`
	Quantity     int          `json:"quantity"`
	Resources    []model.Line `json:"resources"`
}

type ProvisionResult struct {
	ExternalResourceID string `json:"external_resource_id"`
}

type ResourceProvisioner interface {
	Provision(context.Context, ProvisionRequest) (ProvisionResult, error)
}

type ResourceLookupOutcome string

const (
	ResourceExists   ResourceLookupOutcome = "exists"
	ResourceNotFound ResourceLookupOutcome = "not_found"
	ResourceUnknown  ResourceLookupOutcome = "unknown"
)

type ResourceLookupRequest struct {
	AllocationID       string `json:"allocation_id"`
	ExternalResourceID string `json:"external_resource_id,omitempty"`
	CustomerID         string `json:"customer_id,omitempty"`
	ProductID          string `json:"product_id,omitempty"`
	RegionID           string `json:"region_id,omitempty"`
}

type ResourceLookupResult struct {
	Outcome            ResourceLookupOutcome `json:"outcome"`
	ExternalResourceID string                `json:"external_resource_id,omitempty"`
}

// ResourceLookup recovers external resource state by allocation identity and/or
// persisted external resource id. Infrastructure failures must yield UNKNOWN,
// never NOT_FOUND.
type ResourceLookup interface {
	Lookup(context.Context, ResourceLookupRequest) (ResourceLookupResult, error)
}

// ErrProvisionPermanent means the provider rejected creation definitively and
// no in-flight create can later succeed for this allocation identity.
var ErrProvisionPermanent = errors.New("provisioning permanently failed")

// ErrProvisionAmbiguous means the worker cannot tell whether an external
// resource was created. Capacity must be retained pending lookup/reconciliation.
var ErrProvisionAmbiguous = errors.New("provisioning outcome ambiguous")

type IdempotencyRecord struct {
	CustomerID   string
	Key          string
	RequestHash  string
	HTTPStatus   int
	Body         []byte
	AllocationID string
	Complete     bool
	CreatedAt    time.Time
	ExpiresAt    time.Time
}

// IdempotencyClaim is the result of taking a key inside a transaction.
// Fresh means the caller owns the key and must Complete it before committing,
// or return an error so the transaction rolls the claim away.
type IdempotencyClaim struct {
	Fresh  bool
	Record IdempotencyRecord
}

type AllocationQueries interface {
	ReadAllocation(ctx context.Context, customerID, allocationID string) (AllocationSnapshot, error)
	ReadAllocationByClientRequest(ctx context.Context, customerID, clientRequestID string) (AllocationSnapshot, error)
	ReadAllocationList(ctx context.Context, filter AllocationFilter) ([]AllocationSnapshot, error)
	ReadIdempotency(ctx context.Context, customerID, key string) (IdempotencyRecord, error)
}

type CustomerQueries interface {
	ReadCustomerSnapshot(ctx context.Context, customerID string) (model.Customer, model.Contract, error)
}

type RegionRepository interface {
	BeginTx(ctx context.Context) (*gorm.DB, error)
	CommitTx(tx *gorm.DB) error
	LockBootstrap(ctx context.Context, tx *gorm.DB) error
	Insert(ctx context.Context, region model.Region) error
	InsertWithTx(ctx context.Context, tx *gorm.DB, region model.Region) error
	Get(ctx context.Context, id string) (model.Region, error)
	List(ctx context.Context) ([]model.Region, error)
	ListIDs(ctx context.Context, tx *gorm.DB, ids []string) ([]string, error)
}

type PoolRepository interface {
	BeginTx(ctx context.Context) (*gorm.DB, error)
	CommitTx(tx *gorm.DB) error
	Insert(ctx context.Context, pool model.Pool) error
	InsertWithTx(ctx context.Context, tx *gorm.DB, pool model.Pool) error
	Get(ctx context.Context, regionID string, kind model.ResourceKind) (model.Pool, error)
	List(ctx context.Context, regionID string) ([]model.Pool, error)
	Lock(ctx context.Context, tx *gorm.DB, regionID string, kinds []model.ResourceKind) (map[model.ResourceKind]model.Pool, error)
	LockOne(ctx context.Context, tx *gorm.DB, regionID string, kind model.ResourceKind) (model.Pool, error)
	Save(ctx context.Context, tx *gorm.DB, pool model.Pool) error
	AddReserved(ctx context.Context, tx *gorm.DB, regionID string, lines []model.Line) error
	MoveReservedToAllocated(ctx context.Context, tx *gorm.DB, regionID string, lines []model.Line) error
	AddAllocated(ctx context.Context, tx *gorm.DB, regionID string, lines []model.Line) error
}

type ProductRepository interface {
	BeginTx(ctx context.Context) (*gorm.DB, error)
	CommitTx(tx *gorm.DB) error
	Insert(ctx context.Context, product model.Product) error
	InsertWithTx(ctx context.Context, tx *gorm.DB, product model.Product) error
	Get(ctx context.Context, id string) (model.Product, error)
	GetWithTx(ctx context.Context, tx *gorm.DB, id string) (model.Product, error)
	List(ctx context.Context, regionID string) ([]model.Product, error)
	ListIDs(ctx context.Context, tx *gorm.DB, ids []string) ([]string, error)
	SavePolicy(ctx context.Context, tx *gorm.DB, product model.Product) error
	LockSales(ctx context.Context, tx *gorm.DB, productID string) (int, error)
	Sales(ctx context.Context, productID string) (int, error)
	AddSales(ctx context.Context, tx *gorm.DB, productID string, delta int, limit *int) error
}

type CustomerWithResources struct {
	Customer  model.Customer
	Resources []model.ResourceQuota
}

type CustomerCapacity struct {
	Contract     model.Contract
	ResourceUsed map[model.ResourceKind]int64
	ProductUsed  int
}

type CustomerRepository interface {
	BeginTx(ctx context.Context) (*gorm.DB, error)
	CommitTx(tx *gorm.DB) error
	Insert(ctx context.Context, customer model.Customer) error
	InsertWithTx(ctx context.Context, tx *gorm.DB, customer model.Customer) error
	Get(ctx context.Context, id string) (model.Customer, error)
	ListWithResources(ctx context.Context) ([]CustomerWithResources, error)
	Lock(ctx context.Context, tx *gorm.DB, id string) (model.Customer, error)
	SaveContract(ctx context.Context, tx *gorm.DB, contract model.Contract) error
	Contract(ctx context.Context, customerID string) (model.Contract, error)
	ResourceUsage(ctx context.Context, customerID, regionID string) (map[model.ResourceKind]int64, error)
	ProductUsage(ctx context.Context, customerID, productID string) (int, error)
	AddResourceUsage(ctx context.Context, tx *gorm.DB, customerID, regionID string, lines []model.Line) error
	AddProductUsage(ctx context.Context, tx *gorm.DB, customerID, productID string, delta int) error
	// Capacity loads the relevant contract quotas and usage.
	// The caller must acquire the customer lock first.
	Capacity(ctx context.Context, tx *gorm.DB, customerID string, regionID string, productID string) (CustomerCapacity, error)
}

type AllocationFilter struct {
	CustomerID string
	Status     model.Status
	Limit      int
	CursorTime time.Time
	CursorID   string
	HasCursor  bool
}

type AllocationSnapshot struct {
	Allocation  model.Allocation
	ProductCode string
	// HoldDue is status = held and expires_at <= database NOW().
	HoldDue bool
}

type AllocationRepository interface {
	BeginTx(ctx context.Context) (*gorm.DB, error)
	CommitTx(tx *gorm.DB) error
	InsertHeld(ctx context.Context, tx *gorm.DB, alloc model.Allocation, holdTTL time.Duration) (model.Allocation, error)
	GetForUpdate(ctx context.Context, tx *gorm.DB, id string) (model.Allocation, error)
	GetOwnedForUpdate(ctx context.Context, tx *gorm.DB, customerID, allocationID string) (model.Allocation, error)
	// Save writes mutable allocation fields including provisioning metadata.
	// previous is the status the caller read under the row lock; a mismatch
	// means another transaction won.
	Save(ctx context.Context, tx *gorm.DB, allocation model.Allocation, previous model.Status) error
	FindByClientRequest(ctx context.Context, tx *gorm.DB, customerID, clientRequestID string) (model.Allocation, error)
	// ListDueHolds returns overdue held allocations ordered by (expires_at, id).
	// When after is non-nil, only rows strictly after that keyset cursor are returned,
	// so a sweeper can skip poison holds without rediscovering them in the same run.
	ListDueHolds(ctx context.Context, limit int, after *DueHold) ([]DueHold, error)
	// ClaimPendingProvisioning locks a bounded batch of due committed allocations
	// with FOR UPDATE SKIP LOCKED, assigns a new lease in SQL, and returns them.
	ClaimPendingProvisioning(ctx context.Context, tx *gorm.DB, leaseDuration time.Duration, limit int) ([]model.Allocation, error)
	IsHoldDue(ctx context.Context, tx *gorm.DB, id string) (bool, error)
	MarkAllocated(ctx context.Context, tx *gorm.DB, id, leaseToken, externalID string) error
	ScheduleProvisionRetry(ctx context.Context, tx *gorm.DB, id, leaseToken, errMsg string, retryAfter time.Duration) error
	StopProvisionRetries(ctx context.Context, tx *gorm.DB, id, leaseToken, errMsg string) error
	ListAllocatedPage(ctx context.Context, afterID string, limit int) ([]model.Allocation, error)
	ExistsByClientRequest(ctx context.Context, tx *gorm.DB, customerID string, clientRequestID string) (bool, error)
	// NextWalletAttempt increments the held allocation's attempt and returns it.
	// A zero attempt means the row is no longer held.
	NextWalletAttempt(ctx context.Context, customerID, allocationID string) (int, error)
}

type DueHold struct {
	ID        string
	ExpiresAt time.Time
}

type IdempotencyRepository interface {
	BeginTx(ctx context.Context) (*gorm.DB, error)
	CommitTx(tx *gorm.DB) error
	Claim(ctx context.Context, tx *gorm.DB, customerID, key, hash string, ttl time.Duration) (IdempotencyClaim, error)
	Complete(ctx context.Context, tx *gorm.DB, record IdempotencyRecord) error
	DeleteExpired(ctx context.Context, tx *gorm.DB, limit int) (int, error)
}

type AuditRepository interface {
	BeginTx(ctx context.Context) (*gorm.DB, error)
	CommitTx(tx *gorm.DB) error
	Append(ctx context.Context, tx *gorm.DB, event model.AuditEvent) error
	ListByAllocation(ctx context.Context, allocationID string) ([]model.AuditEvent, error)
}
