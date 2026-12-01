package dto

type ReserveRequest struct {
	CustomerID      string            `json:"customer_id" example:"cust-nova"`
	ProductID       string            `json:"product_id" example:"vm.small.thr"`
	Quantity        int               `json:"quantity" example:"1"`
	ClientRequestID string            `json:"client_request_id" example:"req-1"`
	Metadata        map[string]string `json:"metadata"`
}

type LifecycleRequest struct {
	CustomerID string `json:"customer_id" example:"cust-nova"`
}

type ProductRequest struct {
	ID             string               `json:"id"`
	Code           string               `json:"code"`
	Name           string               `json:"name"`
	RegionID       string               `json:"region_id"`
	Requirements   []RequirementRequest `json:"requirements"`
	SalesLimit     *int                 `json:"sales_limit"`
	HoldTTLSeconds int64                `json:"hold_ttl_seconds"`
	Active         *bool                `json:"active"`
}

type ProductUpdateRequest struct {
	Active         *bool  `json:"active,omitempty"`
	HoldTTLSeconds *int64 `json:"hold_ttl_seconds,omitempty"`
	SalesLimit     *int   `json:"sales_limit,omitempty" extensions:"x-nullable"`
}

type RequirementRequest struct {
	Kind   string `json:"kind"`
	Amount int64  `json:"amount"`
}

type NamedResourceRequest struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type PoolRequest struct {
	RegionID string `json:"region_id"`
	Kind     string `json:"kind"`
	Mode     string `json:"mode"`
	Quantum  int64  `json:"quantum"`
	Total    int64  `json:"total"`
}

type UpdatePoolRequest struct {
	Total *int64 `json:"total"`
}

type ContractRequest struct {
	ResourceQuotas *[]ResourceQuotaRequest `json:"resource_quotas"`
	ProductQuotas  *[]ProductQuotaRequest  `json:"product_quotas"`
}

type ResourceQuotaRequest struct {
	RegionID string `json:"region_id"`
	Kind     string `json:"kind"`
	Limit    int64  `json:"limit"`
}

type ProductQuotaRequest struct {
	ProductID string `json:"product_id"`
	Limit     int    `json:"limit"`
}

type SweepRequest struct {
	Limit int `json:"limit"`
}
