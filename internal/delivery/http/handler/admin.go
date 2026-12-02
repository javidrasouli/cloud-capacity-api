package handler

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"time"

	"github.com/javidrasouli/cloud-capacity-api/internal/delivery/http/dto"
	"github.com/javidrasouli/cloud-capacity-api/internal/model"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

type AdminHandler struct {
	svc ports.Administration
	log *zap.Logger
}

func NewAdminHandler(svc ports.Administration, log *zap.Logger) *AdminHandler {
	return &AdminHandler{svc: svc, log: log}
}

// CreateRegion godoc
// @Summary Create a region
// @Tags admin
// @Accept json
// @Produce json
// @Param request body dto.NamedResourceRequest true "Region"
// @Success 201 {object} dto.RegionResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/admin/regions [post]
func (h *AdminHandler) CreateRegion(c *gin.Context) {
	var body dto.NamedResourceRequest
	if err := decode(c.Request, &body); err != nil {
		writeErr(c, h.log, err)
		return
	}
	region, err := model.NewRegion(body.ID, body.Name)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	created, err := h.svc.CreateRegion(c.Request.Context(), region)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	writeJSON(c.Writer, http.StatusCreated, dto.Region(created))
}

// ListRegions godoc
// @Summary List regions
// @Tags admin
// @Produce json
// @Success 200 {object} dto.RegionListResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/admin/regions [get]
func (h *AdminHandler) ListRegions(c *gin.Context) {
	regions, err := h.svc.ListRegions(c.Request.Context())
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	out := make([]any, len(regions))
	for i, region := range regions {
		out[i] = dto.Region(region)
	}
	writeJSON(c.Writer, http.StatusOK, map[string]any{"regions": out})
}

// CreatePool godoc
// @Summary Create a resource pool
// @Description Creates the supply of one resource kind in a region.
// @Tags admin
// @Accept json
// @Produce json
// @Param request body dto.PoolRequest true "Pool"
// @Success 201 {object} dto.PoolResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/admin/pools [post]
func (h *AdminHandler) CreatePool(c *gin.Context) {
	var body dto.PoolRequest
	if err := decode(c.Request, &body); err != nil {
		writeErr(c, h.log, err)
		return
	}
	kind, err := model.ParseKind(body.Kind)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	pool, err := model.NewPool(body.RegionID, kind, model.SupplyMode(body.Mode), body.Quantum, body.Total)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	created, err := h.svc.CreatePool(c.Request.Context(), pool)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	writeJSON(c.Writer, http.StatusCreated, dto.Pool(created))
}

// ListPools godoc
// @Summary List resource pools
// @Tags admin
// @Produce json
// @Param region_id query string false "Filter by region ID"
// @Success 200 {object} dto.PoolListResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/admin/pools [get]
func (h *AdminHandler) ListPools(c *gin.Context) {
	regionID, err := optionalRegionID(c.Query("region_id"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	pools, err := h.svc.ListPools(c.Request.Context(), regionID)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	out := make([]any, len(pools))
	for i, pool := range pools {
		out[i] = dto.Pool(pool)
	}
	writeJSON(c.Writer, http.StatusOK, map[string]any{"pools": out})
}

// UpdatePool godoc
// @Summary Update pool total capacity
// @Description Changes total capacity only when the new total still covers reserved and allocated capacity.
// @Tags admin
// @Accept json
// @Produce json
// @Param regionID path string true "Region ID"
// @Param kind path string true "Resource kind" Enums(cpu, ram, storage, gpu, public_ip, managed_postgres, managed_kubernetes)
// @Param request body dto.UpdatePoolRequest true "New total"
// @Success 200 {object} dto.PoolResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/admin/pools/{regionID}/{kind} [patch]
func (h *AdminHandler) UpdatePool(c *gin.Context) {
	var body dto.UpdatePoolRequest
	if err := decode(c.Request, &body); err != nil {
		writeErr(c, h.log, err)
		return
	}
	if body.Total == nil {
		writeErr(c, h.log, model.ErrTotalRequired)
		return
	}
	regionID, err := requireRegionID(pathValue(c, "regionID"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	kind, derr := model.ParseKind(pathValue(c, "kind"))
	if derr != nil {
		writeErr(c, h.log, derr)
		return
	}
	pool, err := h.svc.UpdatePoolTotal(c.Request.Context(), regionID, kind, *body.Total)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	writeJSON(c.Writer, http.StatusOK, dto.Pool(pool))
}

// CreateProduct godoc
// @Summary Create a product
// @Description Creates a sellable SKU and its per-instance resource recipe.
// @Tags admin
// @Accept json
// @Produce json
// @Param request body dto.ProductRequest true "Product"
// @Success 201 {object} dto.ProductResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/admin/products [post]
func (h *AdminHandler) CreateProduct(c *gin.Context) {
	var body dto.ProductRequest
	if err := decode(c.Request, &body); err != nil {
		writeErr(c, h.log, err)
		return
	}
	reqs, err := requirementsFrom(body.Requirements)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	active := true
	if body.Active != nil {
		active = *body.Active
	}
	ttl, derr := holdTTL(body.HoldTTLSeconds)
	if derr != nil {
		writeErr(c, h.log, derr)
		return
	}
	product, derr := model.NewProduct(body.ID, body.Code, body.Name, body.RegionID, reqs, body.SalesLimit, ttl, active)
	if derr != nil {
		writeErr(c, h.log, derr)
		return
	}
	created, err := h.svc.CreateProduct(c.Request.Context(), product)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	writeJSON(c.Writer, http.StatusCreated, dto.Product(created))
}

// UpdateProduct godoc
// @Summary Update mutable product fields
// @Description Updates active, hold_ttl_seconds or sales_limit. A null sales_limit removes the cap.
// @Tags admin
// @Accept json
// @Produce json
// @Param productID path string true "Product ID"
// @Param request body dto.ProductUpdateRequest true "Product fields to update"
// @Success 200 {object} dto.ProductResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/admin/products/{productID} [patch]
func (h *AdminHandler) UpdateProduct(c *gin.Context) {
	var raw map[string]json.RawMessage
	if err := decode(c.Request, &raw); err != nil {
		writeErr(c, h.log, err)
		return
	}
	if len(raw) == 0 {
		writeErr(c, h.log, model.ErrEmptyPatch)
		return
	}
	for field := range raw {
		switch field {
		case "active", "hold_ttl_seconds", "sales_limit":
		default:
			writeErr(c, h.log, model.ErrUnknownProductField.WithArgs(field))
			return
		}
	}
	var upd ports.ProductUpdate
	if v, ok := raw["active"]; ok {
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			writeErr(c, h.log, model.ErrActiveNull)
			return
		}
		var active bool
		if err := json.Unmarshal(v, &active); err != nil {
			writeErr(c, h.log, model.ErrActiveBoolean)
			return
		}
		upd.Active = &active
	}
	if v, ok := raw["hold_ttl_seconds"]; ok {
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			writeErr(c, h.log, model.ErrHoldTTLNull)
			return
		}
		var seconds int64
		if err := json.Unmarshal(v, &seconds); err != nil {
			writeErr(c, h.log, model.ErrHoldTTLInteger)
			return
		}
		ttl, derr := holdTTL(seconds)
		if derr != nil {
			writeErr(c, h.log, derr)
			return
		}
		upd.HoldTTL = &ttl
	}

	if v, ok := raw["sales_limit"]; ok {
		upd.SalesLimitSet = true
		if !bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			var n int
			if err := json.Unmarshal(v, &n); err != nil {
				writeErr(c, h.log, model.ErrSalesLimitType)
				return
			}
			if n <= 0 || int64(n) > math.MaxInt32 {
				writeErr(c, h.log, model.ErrSalesLimitInvalid)
				return
			}
			upd.SalesLimit = &n
		}
	}

	productID, err := requireProductID(pathValue(c, "productID"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	product, err := h.svc.UpdateProduct(c.Request.Context(), productID, upd)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}

	writeJSON(c.Writer, http.StatusOK, dto.Product(product))
}

// ListProducts godoc
// @Summary List products
// @Tags admin
// @Produce json
// @Param region_id query string false "Filter by region ID"
// @Success 200 {object} dto.ProductListResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/admin/products [get]
func (h *AdminHandler) ListProducts(c *gin.Context) {
	regionID, err := optionalRegionID(c.Query("region_id"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	products, err := h.svc.ListProducts(c.Request.Context(), regionID)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	out := make([]any, len(products))
	for i, product := range products {
		out[i] = dto.Product(product)
	}
	writeJSON(c.Writer, http.StatusOK, map[string]any{"products": out})
}

// CreateCustomer godoc
// @Summary Create a customer
// @Tags admin
// @Accept json
// @Produce json
// @Param request body dto.NamedResourceRequest true "Customer"
// @Success 201 {object} dto.CustomerResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/admin/customers [post]
func (h *AdminHandler) CreateCustomer(c *gin.Context) {
	var body dto.NamedResourceRequest
	if err := decode(c.Request, &body); err != nil {
		writeErr(c, h.log, err)
		return
	}
	customer, err := model.NewCustomer(body.ID, body.Name)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	created, err := h.svc.CreateCustomer(c.Request.Context(), customer)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	writeJSON(c.Writer, http.StatusCreated, map[string]string{"id": created.ID, "name": created.Name})
}

// ListCustomers godoc
// @Summary List customers and their resource quotas
// @Tags admin
// @Produce json
// @Success 200 {object} dto.CustomerResourcesListResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/admin/customers [get]
func (h *AdminHandler) ListCustomers(c *gin.Context) {
	customers, err := h.svc.ListCustomers(c.Request.Context())
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	out := make([]any, len(customers))
	for i, customer := range customers {
		out[i] = dto.CustomerResources(customer)
	}
	writeJSON(c.Writer, http.StatusOK, map[string]any{"customers": out})
}

// GetCustomer godoc
// @Summary Get a customer and contract
// @Tags admin
// @Produce json
// @Param customerID path string true "Customer ID"
// @Success 200 {object} dto.CustomerResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/admin/customers/{customerID} [get]
func (h *AdminHandler) GetCustomer(c *gin.Context) {
	customerID, err := requireCustomerID(pathValue(c, "customerID"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	customer, contract, err := h.svc.GetCustomer(c.Request.Context(), customerID)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	writeJSON(c.Writer, http.StatusOK, map[string]any{
		"id":       customer.ID,
		"name":     customer.Name,
		"contract": dto.Contract(contract),
	})
}

// PutContract godoc
// @Summary Replace a customer contract
// @Description Replaces resource and product quotas for the customer.
// @Tags admin
// @Accept json
// @Produce json
// @Param customerID path string true "Customer ID"
// @Param request body dto.ContractRequest true "Contract quotas"
// @Success 200 {object} dto.ContractResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/admin/customers/{customerID}/contract [put]
func (h *AdminHandler) PutContract(c *gin.Context) {
	var body dto.ContractRequest
	if err := decode(c.Request, &body); err != nil {
		writeErr(c, h.log, err)
		return
	}
	if body.ResourceQuotas == nil || body.ProductQuotas == nil {
		writeErr(c, h.log, model.ErrContractQuotasRequired)
		return
	}
	resources := make([]model.ResourceQuota, len(*body.ResourceQuotas))
	for i, q := range *body.ResourceQuotas {
		kind, derr := model.ParseKind(q.Kind)
		if derr != nil {
			writeErr(c, h.log, derr)
			return
		}
		resources[i] = model.ResourceQuota{RegionID: q.RegionID, Kind: kind, Limit: q.Limit}
	}
	products := make([]model.ProductQuota, len(*body.ProductQuotas))
	for i, q := range *body.ProductQuotas {
		products[i] = model.ProductQuota{ProductID: q.ProductID, Limit: q.Limit}
	}
	contract, derr := model.NewContract(pathValue(c, "customerID"), resources, products)
	if derr != nil {
		writeErr(c, h.log, derr)
		return
	}
	saved, err := h.svc.PutContract(c.Request.Context(), contract)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	writeJSON(c.Writer, http.StatusOK, dto.Contract(saved))
}

// Release godoc
// @Summary Release a committed allocation
// @Description Returns committed or allocated capacity to internal pools. The customer release route refuses a committed allocation while provisioning may still succeed. Does not call an external destroy API and does not refund the wallet charge. Repeating a successful call is idempotent.
// @Tags admin
// @Accept json
// @Produce json
// @Param allocationID path string true "Allocation ID"
// @Param Idempotency-Key header string true "Idempotency key"
// @Param request body dto.LifecycleRequest true "Owning customer"
// @Success 200 {object} dto.AllocationResponse
// @Header 200 {string} Idempotent-Replayed "true when this key already completed"
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/admin/allocations/{allocationID}/release [post]
func (h *AdminHandler) Release(c *gin.Context) {
	var body dto.LifecycleRequest
	if err := decode(c.Request, &body); err != nil {
		writeErr(c, h.log, err)
		return
	}
	idempotencyKey, err := requireIdempotencyKey(c.GetHeader("Idempotency-Key"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	customerID, err := requireCustomerID(body.CustomerID)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	allocationID, err := requireAllocationID(pathValue(c, "allocationID"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	call := callFrom(c)
	call.Actor = "admin"
	res, err := h.svc.Release(c.Request.Context(), ports.LifecycleInput{
		AllocationID:   allocationID,
		CustomerID:     customerID,
		IdempotencyKey: idempotencyKey,
		Call:           call,
	})
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	writeResult(c.Writer, res)
}

// Sweep godoc
// @Summary Expire overdue holds
// @Description Expires up to limit overdue holds immediately and returns their capacity. A non-positive or omitted limit defaults to 50.
// @Tags admin
// @Accept json
// @Produce json
// @Param request body dto.SweepRequest false "Optional sweep limit"
// @Success 200 {object} dto.SweepResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/admin/sweep [post]
func (h *AdminHandler) Sweep(c *gin.Context) {
	var body dto.SweepRequest
	if c.Request.ContentLength != 0 {
		if err := decode(c.Request, &body); err != nil {
			writeErr(c, h.log, err)
			return
		}
	}
	n, err := h.svc.Sweep(c.Request.Context(), body.Limit)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	writeJSON(c.Writer, http.StatusOK, map[string]int{"expired": n})
}

func requirementsFrom(in []dto.RequirementRequest) ([]model.Requirement, error) {
	out := make([]model.Requirement, len(in))
	for i, req := range in {
		kind, err := model.ParseKind(req.Kind)
		if err != nil {
			return nil, err
		}
		out[i] = model.Requirement{Kind: kind, Amount: req.Amount}
	}
	return out, nil
}

func holdTTL(seconds int64) (time.Duration, error) {
	const maxSeconds = int64(model.MaxHoldTTL / time.Second)
	const minSeconds = int64(model.MinHoldTTL / time.Second)
	if seconds < minSeconds || seconds > maxSeconds {
		return 0, model.ErrHoldTTLInvalid
	}
	return time.Duration(seconds) * time.Second, nil
}
