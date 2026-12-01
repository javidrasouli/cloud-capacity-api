package postgres

import (
	"encoding/json"
	"time"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
)

type RegionRow struct {
	ID   string `gorm:"column:id;primaryKey"`
	Name string `gorm:"column:name"`
}

func (RegionRow) TableName() string { return "regions" }

type ResourcePoolRow struct {
	RegionID  string `gorm:"column:region_id;primaryKey"`
	Kind      string `gorm:"column:kind;primaryKey"`
	Mode      string `gorm:"column:mode"`
	Quantum   int64  `gorm:"column:quantum"`
	Total     int64  `gorm:"column:total"`
	Reserved  int64  `gorm:"column:reserved"`
	Allocated int64  `gorm:"column:allocated"`
	Version   int64  `gorm:"column:version"`
}

func (ResourcePoolRow) TableName() string { return "resource_pools" }

func poolFromRow(r ResourcePoolRow) model.Pool {
	return model.Pool{
		RegionID:  r.RegionID,
		Kind:      model.ResourceKind(r.Kind),
		Mode:      model.SupplyMode(r.Mode),
		Quantum:   r.Quantum,
		Total:     r.Total,
		Reserved:  r.Reserved,
		Allocated: r.Allocated,
		Version:   r.Version,
	}
}

type ProductRow struct {
	ID           string `gorm:"column:id;primaryKey"`
	Code         string `gorm:"column:code"`
	Name         string `gorm:"column:name"`
	RegionID     string `gorm:"column:region_id"`
	Requirements []byte `gorm:"column:requirements"`
	SalesLimit   *int   `gorm:"column:sales_limit"`
	HoldTTLNs    int64  `gorm:"column:hold_ttl_ns"`
	Active       bool   `gorm:"column:active"`
}

func (ProductRow) TableName() string { return "products" }

func productFromRow(r ProductRow) (model.Product, error) {
	var reqs []model.Requirement
	if len(r.Requirements) > 0 {
		if err := json.Unmarshal(r.Requirements, &reqs); err != nil {
			return model.Product{}, err
		}
	}
	return model.Product{
		ID: r.ID, Code: r.Code, Name: r.Name, RegionID: r.RegionID,
		Requirements: reqs, SalesLimit: r.SalesLimit,
		HoldTTL: time.Duration(r.HoldTTLNs), Active: r.Active,
	}, nil
}

type ProductSalesRow struct {
	ProductID string `gorm:"column:product_id;primaryKey"`
	Count     int    `gorm:"column:count"`
}

func (ProductSalesRow) TableName() string { return "product_sales" }

type CustomerRow struct {
	ID   string `gorm:"column:id;primaryKey"`
	Name string `gorm:"column:name"`
}

func (CustomerRow) TableName() string { return "customers" }

type AllocationRow struct {
	ID                 string     `gorm:"column:id;primaryKey"`
	CustomerID         string     `gorm:"column:customer_id"`
	ProductID          string     `gorm:"column:product_id"`
	RegionID           string     `gorm:"column:region_id"`
	Quantity           int        `gorm:"column:quantity"`
	Status             string     `gorm:"column:status"`
	ClientRequestID    *string    `gorm:"column:client_request_id"`
	Resources          []byte     `gorm:"column:resources"`
	Metadata           []byte     `gorm:"column:metadata"`
	ExpiresAt          time.Time  `gorm:"column:expires_at"`
	CreatedAt          time.Time  `gorm:"column:created_at;autoCreateTime:false;autoUpdateTime:false;default:now()"`
	UpdatedAt          time.Time  `gorm:"column:updated_at;autoCreateTime:false;autoUpdateTime:false;default:now()"`
	ExternalResourceID *string    `gorm:"column:external_resource_id"`
	WalletAttempt      int        `gorm:"column:wallet_attempt"`
	ProvisionAttempts  int        `gorm:"column:provision_attempts"`
	NextRetryAt        *time.Time `gorm:"column:next_retry_at"`
	LastProvisionError *string    `gorm:"column:last_provision_error"`
	LeaseUntil         *time.Time `gorm:"column:lease_until"`
	LeaseToken         *string    `gorm:"column:lease_token"`
	ProvisionedAt      *time.Time `gorm:"column:provisioned_at"`
}

func (AllocationRow) TableName() string { return "allocations" }

func allocFromRow(r AllocationRow) (model.Allocation, error) {
	var lines []model.Line
	if len(r.Resources) > 0 {
		if err := json.Unmarshal(r.Resources, &lines); err != nil {
			return model.Allocation{}, err
		}
	}
	meta := map[string]string{}
	if len(r.Metadata) > 0 && string(r.Metadata) != "null" {
		_ = json.Unmarshal(r.Metadata, &meta)
	}
	a := model.Allocation{
		ID: r.ID, CustomerID: r.CustomerID, ProductID: r.ProductID, RegionID: r.RegionID,
		Quantity: r.Quantity, Status: model.Status(r.Status), Lines: lines, Metadata: meta,
		ExpiresAt: r.ExpiresAt.UTC(), CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
		WalletAttempt: r.WalletAttempt, ProvisionAttempts: r.ProvisionAttempts,
	}
	if r.ClientRequestID != nil {
		a.ClientRequestID = *r.ClientRequestID
	}
	if r.ExternalResourceID != nil {
		a.ExternalResourceID = *r.ExternalResourceID
	}
	if r.LastProvisionError != nil {
		a.LastProvisionError = *r.LastProvisionError
	}
	if r.LeaseToken != nil {
		a.LeaseToken = *r.LeaseToken
	}
	if r.NextRetryAt != nil {
		t := r.NextRetryAt.UTC()
		a.NextRetryAt = &t
	}
	if r.LeaseUntil != nil {
		t := r.LeaseUntil.UTC()
		a.LeaseUntil = &t
	}
	if r.ProvisionedAt != nil {
		t := r.ProvisionedAt.UTC()
		a.ProvisionedAt = &t
	}
	return a, nil
}

type IdempotencyRow struct {
	CustomerID   string    `gorm:"column:customer_id;primaryKey"`
	IdemKey      string    `gorm:"column:idem_key;primaryKey"`
	RequestHash  string    `gorm:"column:request_hash"`
	HTTPStatus   int       `gorm:"column:http_status"`
	Response     []byte    `gorm:"column:response"`
	AllocationID *string   `gorm:"column:allocation_id"`
	Complete     bool      `gorm:"column:complete"`
	CreatedAt    time.Time `gorm:"column:created_at;autoCreateTime:false;default:now()"`
	ExpiresAt    time.Time `gorm:"column:expires_at"`
}

func (IdempotencyRow) TableName() string { return "idempotency_keys" }

type AuditRow struct {
	ID           string    `gorm:"column:id;primaryKey"`
	AllocationID *string   `gorm:"column:allocation_id"`
	CustomerID   *string   `gorm:"column:customer_id"`
	EventType    string    `gorm:"column:event_type"`
	Actor        string    `gorm:"column:actor"`
	At           time.Time `gorm:"column:at"`
	Detail       []byte    `gorm:"column:detail"`
}

func (AuditRow) TableName() string { return "audit_events" }

type ResourceQuotaRow struct {
	CustomerID  string `gorm:"column:customer_id;primaryKey"`
	RegionID    string `gorm:"column:region_id;primaryKey"`
	Kind        string `gorm:"column:kind;primaryKey"`
	LimitAmount int64  `gorm:"column:limit_amount"`
}

func (ResourceQuotaRow) TableName() string { return "resource_quotas" }

type ProductQuotaRow struct {
	CustomerID string `gorm:"column:customer_id;primaryKey"`
	ProductID  string `gorm:"column:product_id;primaryKey"`
	LimitCount int    `gorm:"column:limit_count"`
}

func (ProductQuotaRow) TableName() string { return "product_quotas" }

type CustomerResourceUsageRow struct {
	CustomerID string `gorm:"column:customer_id;primaryKey"`
	RegionID   string `gorm:"column:region_id;primaryKey"`
	Kind       string `gorm:"column:kind;primaryKey"`
	Amount     int64  `gorm:"column:amount"`
}

func (CustomerResourceUsageRow) TableName() string { return "customer_resource_usage" }

type CustomerProductUsageRow struct {
	CustomerID string `gorm:"column:customer_id;primaryKey"`
	ProductID  string `gorm:"column:product_id;primaryKey"`
	Count      int    `gorm:"column:count"`
}

func (CustomerProductUsageRow) TableName() string { return "customer_product_usage" }
