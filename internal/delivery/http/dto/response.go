package dto

import (
	"time"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

// The response structs describe the public HTTP schema for Swagger. Runtime
// mapping functions below deliberately keep domain entities out of handlers.
type StatusResponse struct {
	Status string `json:"status"`
}

type ErrorResponse struct {
	Code  int    `json:"code"`
	Error string `json:"error"`
}

type RegionResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type RegionListResponse struct {
	Regions []RegionResponse `json:"regions"`
}

type PoolResponse struct {
	RegionID  string `json:"region_id"`
	Kind      string `json:"kind"`
	Mode      string `json:"mode"`
	Unit      string `json:"unit"`
	Quantum   int64  `json:"quantum"`
	Total     int64  `json:"total"`
	Reserved  int64  `json:"reserved"`
	Allocated int64  `json:"allocated"`
	Available int64  `json:"available"`
	Version   int64  `json:"version"`
}

type PoolListResponse struct {
	Pools []PoolResponse `json:"pools"`
}

type RequirementResponse struct {
	Kind   string `json:"kind"`
	Amount int64  `json:"amount"`
	Unit   string `json:"unit"`
}

type ProductResponse struct {
	ID             string                `json:"id"`
	Code           string                `json:"code"`
	Name           string                `json:"name"`
	RegionID       string                `json:"region_id"`
	Requirements   []RequirementResponse `json:"requirements"`
	SalesLimit     *int                  `json:"sales_limit" extensions:"x-nullable"`
	HoldTTLSeconds int64                 `json:"hold_ttl_seconds"`
	Active         bool                  `json:"active"`
}

type ProductListResponse struct {
	Products []ProductResponse `json:"products"`
}

type CustomerResponse struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Contract *ContractResponse `json:"contract,omitempty"`
}

type CustomerResourcesResponse struct {
	ID        string                  `json:"id"`
	Name      string                  `json:"name"`
	Resources []ResourceQuotaResponse `json:"resources"`
}

type CustomerResourcesListResponse struct {
	Customers []CustomerResourcesResponse `json:"customers"`
}

type ResourceQuotaResponse struct {
	RegionID string `json:"region_id"`
	Kind     string `json:"kind"`
	Limit    int64  `json:"limit"`
	Unit     string `json:"unit"`
}

type ProductQuotaResponse struct {
	ProductID string `json:"product_id"`
	Limit     int    `json:"limit"`
}

type ContractResponse struct {
	CustomerID     string                  `json:"customer_id"`
	ResourceQuotas []ResourceQuotaResponse `json:"resource_quotas"`
	ProductQuotas  []ProductQuotaResponse  `json:"product_quotas"`
}

type ResourceLineResponse struct {
	Kind   string `json:"kind"`
	Amount int64  `json:"amount"`
	Unit   string `json:"unit"`
}

type AllocationResponse struct {
	ID                 string                 `json:"id"`
	CustomerID         string                 `json:"customer_id"`
	ProductID          string                 `json:"product_id"`
	ProductCode        string                 `json:"product_code,omitempty"`
	RegionID           string                 `json:"region_id"`
	Quantity           int                    `json:"quantity"`
	Status             string                 `json:"status" enums:"held,committed,allocated,cancelled,expired,released"`
	ClientRequestID    string                 `json:"client_request_id,omitempty"`
	ExternalResourceID string                 `json:"external_resource_id,omitempty"`
	Resources          []ResourceLineResponse `json:"resources"`
	Metadata           map[string]string      `json:"metadata,omitempty"`
	ExpiresAt          time.Time              `json:"expires_at"`
	CreatedAt          time.Time              `json:"created_at"`
	UpdatedAt          time.Time              `json:"updated_at"`
	ProvisionedAt      *time.Time             `json:"provisioned_at,omitempty"`
}

type AllocationPageResponse struct {
	Allocations []AllocationResponse `json:"allocations"`
	NextCursor  string               `json:"next_cursor,omitempty"`
}

type EventResponse struct {
	ID           string            `json:"id"`
	AllocationID string            `json:"allocation_id,omitempty"`
	CustomerID   string            `json:"customer_id,omitempty"`
	Type         string            `json:"type"`
	Actor        string            `json:"actor"`
	At           time.Time         `json:"at"`
	Detail       map[string]string `json:"detail,omitempty"`
}

type EventListResponse struct {
	Events []EventResponse `json:"events"`
}

type CapacityReportResponse struct {
	NextCursor string                    `json:"next_cursor,omitempty"`
	CustomerID string                    `json:"customer_id,omitempty"`
	RegionID   string                    `json:"region_id,omitempty"`
	Products   []ProductCapacityResponse `json:"products"`
}

type ProductCapacityResponse struct {
	ProductID            string                     `json:"product_id"`
	Code                 string                     `json:"code"`
	Name                 string                     `json:"name"`
	RegionID             string                     `json:"region_id"`
	Active               bool                       `json:"active"`
	HoldTTLSeconds       int64                      `json:"hold_ttl_seconds"`
	SalesLimit           *int                       `json:"sales_limit"`
	SalesUsed            int                        `json:"sales_used"`
	ContractProductLimit *int                       `json:"contract_product_limit,omitempty"`
	ContractProductUsed  *int                       `json:"contract_product_used,omitempty"`
	SellableInstances    int                        `json:"sellable_instances"`
	LimitingFactor       string                     `json:"limiting_factor"`
	Resources            []ResourceCapacityResponse `json:"resources"`
}

type ResourceCapacityResponse struct {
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

type SweepResponse struct {
	Expired int `json:"expired"`
}

func Allocation(a model.Allocation, productCode string) AllocationResponse {
	lines := make([]ResourceLineResponse, len(a.Lines))
	for i, line := range a.Lines {
		lines[i] = ResourceLineResponse{Kind: string(line.Kind), Amount: line.Amount, Unit: line.Kind.Unit()}
	}

	var meta map[string]string
	if len(a.Metadata) > 0 {
		meta = a.Metadata
	}

	out := AllocationResponse{
		ID:                 a.ID,
		CustomerID:         a.CustomerID,
		ProductID:          a.ProductID,
		ProductCode:        productCode,
		RegionID:           a.RegionID,
		Quantity:           a.Quantity,
		Status:             string(a.Status),
		ClientRequestID:    a.ClientRequestID,
		ExternalResourceID: a.ExternalResourceID,
		Resources:          lines,
		Metadata:           meta,
		ExpiresAt:          a.ExpiresAt.UTC(),
		CreatedAt:          a.CreatedAt.UTC(),
		UpdatedAt:          a.UpdatedAt.UTC(),
	}
	if a.ProvisionedAt != nil {
		t := a.ProvisionedAt.UTC()
		out.ProvisionedAt = &t
	}

	return out
}

func AllocationPage(list ports.AllocationList) AllocationPageResponse {
	out := AllocationPageResponse{
		Allocations: make([]AllocationResponse, 0, len(list.Items)),
		NextCursor:  list.NextCursor,
	}
	for _, item := range list.Items {
		out.Allocations = append(out.Allocations, Allocation(item.Allocation, item.ProductCode))
	}

	return out
}

func Event(e model.AuditEvent) EventResponse {
	return EventResponse{
		ID:           e.ID,
		AllocationID: e.AllocationID,
		CustomerID:   e.CustomerID,
		Type:         e.Type,
		Actor:        e.Actor,
		At:           e.At.UTC(),
		Detail:       e.Detail,
	}
}

func Events(events []model.AuditEvent) EventListResponse {
	out := make([]EventResponse, len(events))
	for i, event := range events {
		out[i] = Event(event)
	}

	return EventListResponse{Events: out}
}

func CapacityReport(report ports.CapacityReport) CapacityReportResponse {
	products := make([]ProductCapacityResponse, len(report.Products))
	for i, product := range report.Products {
		resources := make([]ResourceCapacityResponse, len(product.Resources))
		for j, resource := range product.Resources {
			resources[j] = ResourceCapacityResponse{
				Kind:              resource.Kind,
				Mode:              resource.Mode,
				Unit:              resource.Unit,
				Quantum:           resource.Quantum,
				PerInstance:       resource.PerInstance,
				PoolTotal:         resource.PoolTotal,
				PoolAvailable:     resource.PoolAvailable,
				ContractLimit:     resource.ContractLimit,
				ContractUsed:      resource.ContractUsed,
				ContractRemaining: resource.ContractRemaining,
			}
		}
		products[i] = ProductCapacityResponse{
			ProductID:            product.ProductID,
			Code:                 product.Code,
			Name:                 product.Name,
			RegionID:             product.RegionID,
			Active:               product.Active,
			HoldTTLSeconds:       product.HoldTTLSeconds,
			SalesLimit:           product.SalesLimit,
			SalesUsed:            product.SalesUsed,
			ContractProductLimit: product.ContractProductLimit,
			ContractProductUsed:  product.ContractProductUsed,
			SellableInstances:    product.SellableInstances,
			LimitingFactor:       product.LimitingFactor,
			Resources:            resources,
		}
	}

	return CapacityReportResponse{
		NextCursor: report.NextCursor,
		CustomerID: report.CustomerID,
		RegionID:   report.RegionID,
		Products:   products,
	}
}

func Region(region model.Region) map[string]string {
	return map[string]string{"id": region.ID, "name": region.Name}
}

func Pool(pool model.Pool) map[string]any {
	return map[string]any{
		"region_id": pool.RegionID,
		"kind":      pool.Kind,
		"mode":      pool.Mode,
		"unit":      pool.Kind.Unit(),
		"quantum":   pool.Quantum,
		"total":     pool.Total,
		"reserved":  pool.Reserved,
		"allocated": pool.Allocated,
		"available": pool.Available(),
		"version":   pool.Version,
	}
}

func Product(product model.Product) map[string]any {
	reqs := make([]map[string]any, len(product.Requirements))
	for i, req := range product.Requirements {
		reqs[i] = map[string]any{"kind": req.Kind, "amount": req.Amount, "unit": req.Kind.Unit()}
	}
	return map[string]any{
		"id":               product.ID,
		"code":             product.Code,
		"name":             product.Name,
		"region_id":        product.RegionID,
		"requirements":     reqs,
		"sales_limit":      product.SalesLimit,
		"hold_ttl_seconds": int64(product.HoldTTL / time.Second),
		"active":           product.Active,
	}
}

func CustomerResources(customer ports.CustomerWithResources) map[string]any {
	resources := make([]map[string]any, len(customer.Resources))
	for i, q := range customer.Resources {
		resources[i] = map[string]any{"region_id": q.RegionID, "kind": q.Kind, "limit": q.Limit, "unit": q.Kind.Unit()}
	}
	return map[string]any{
		"id":        customer.Customer.ID,
		"name":      customer.Customer.Name,
		"resources": resources,
	}
}

func Contract(contract model.Contract) map[string]any {
	resources := make([]map[string]any, len(contract.ResourceQuotas))
	for i, q := range contract.ResourceQuotas {
		resources[i] = map[string]any{"region_id": q.RegionID, "kind": q.Kind, "limit": q.Limit, "unit": q.Kind.Unit()}
	}
	products := make([]map[string]any, len(contract.ProductQuotas))
	for i, q := range contract.ProductQuotas {
		products[i] = map[string]any{"product_id": q.ProductID, "limit": q.Limit}
	}
	return map[string]any{
		"customer_id":     contract.CustomerID,
		"resource_quotas": resources,
		"product_quotas":  products,
	}
}
