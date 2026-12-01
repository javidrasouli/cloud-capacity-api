package handler

import (
	"context"
	"net/http"

	"github.com/javidrasouli/cloud-capacity-api/internal/delivery/http/dto"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

type AllocationHandler struct {
	svc ports.Allocations
	log *zap.Logger
}

func NewAllocationHandler(svc ports.Allocations, log *zap.Logger) *AllocationHandler {
	return &AllocationHandler{svc: svc, log: log}
}

// Capacity godoc
// @Summary Show sellable capacity
// @Description Returns products and the capacity currently sellable to a customer after pool, contract, quota and sales-limit checks.
// @Tags allocations
// @Produce json
// @Param customer_id query string false "Customer ID bound by the upstream gateway; omission is for authorized internal callers only"
// @Param region_id query string false "Filter by region ID"
// @Param product_id query string false "Filter by product ID"
// @Param limit query int false "Page size (default 50, maximum 200)"
// @Param cursor query string false "Cursor from previous page; keep filters unchanged"
// @Success 200 {object} dto.CapacityReportResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/capacity [get]
func (h *AllocationHandler) Capacity(c *gin.Context) {
	customerID, err := optionalCustomerID(c.Query("customer_id"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	regionID, err := optionalRegionID(c.Query("region_id"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	productID, err := optionalProductID(c.Query("product_id"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}

	rawLimit, hasLimit := c.GetQuery("limit")
	limit, err := pageLimit(rawLimit, hasLimit)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}

	report, err := h.svc.Capacity(c.Request.Context(), customerID, regionID, productID, ports.CapacityPageOptions{Limit: limit, Cursor: c.Query("cursor")})
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	writeJSON(c.Writer, http.StatusOK, dto.CapacityReport(report))
}

// CreateAllocation godoc
// @Summary Reserve product capacity
// @Description Atomically reserves all resources for a temporary hold. The idempotency key and client request ID are required.
// @Tags allocations
// @Accept json
// @Produce json
// @Param Idempotency-Key header string true "Idempotency key"
// @Param X-Actor header string false "Actor recorded in the audit log" default(api)
// @Param request body dto.ReserveRequest true "Reservation request"
// @Success 201 {object} dto.AllocationResponse
// @Header 201 {string} Location "Path of the created allocation"
// @Success 200 {object} dto.AllocationResponse "Idempotent replay"
// @Header 200 {string} Idempotent-Replayed "true when this key already completed"
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 422 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/allocations [post]
func (h *AllocationHandler) CreateAllocation(c *gin.Context) {
	var body dto.ReserveRequest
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
	productID, err := requireProductID(body.ProductID)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	clientRequestID, err := requireClientRequestID(body.ClientRequestID)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	if body.Quantity < 1 || body.Quantity > model.MaxQuantity {
		writeErr(c, h.log, model.ErrQuantityInvalid)
		return
	}
	metadata, err := model.NormalizeMetadata(body.Metadata)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	res, err := h.svc.RequestCapacity(c.Request.Context(), ports.ReserveInput{
		CustomerID:      customerID,
		ProductID:       productID,
		Quantity:        body.Quantity,
		ClientRequestID: clientRequestID,
		IdempotencyKey:  idempotencyKey,
		Metadata:        metadata,
		Call:            callFrom(c),
	})
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	writeResult(c.Writer, res)
}

// GetAllocation godoc
// @Summary Get an allocation
// @Description Returns the current allocation state for its owning customer.
// @Tags allocations
// @Produce json
// @Param allocationID path string true "Allocation ID"
// @Param customer_id query string true "Owning customer ID"
// @Success 200 {object} dto.AllocationResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/allocations/{allocationID} [get]
func (h *AllocationHandler) GetAllocation(c *gin.Context) {
	customerID, err := requireCustomerID(c.Query("customer_id"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	allocationID, err := requireAllocationID(pathValue(c, "allocationID"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}

	snapshot, err := h.svc.GetAllocation(c.Request.Context(), customerID, allocationID)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}

	writeJSON(c.Writer, http.StatusOK, dto.Allocation(snapshot.Allocation, snapshot.ProductCode))
}

// ListEvents godoc
// @Summary List allocation events
// @Description Returns the ordered audit trail for an allocation owned by the customer.
// @Tags allocations
// @Produce json
// @Param allocationID path string true "Allocation ID"
// @Param customer_id query string true "Owning customer ID"
// @Success 200 {object} dto.EventListResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/allocations/{allocationID}/events [get]
func (h *AllocationHandler) ListEvents(c *gin.Context) {
	customerID, err := requireCustomerID(c.Query("customer_id"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	allocationID, err := requireAllocationID(pathValue(c, "allocationID"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	events, err := h.svc.ListEvents(c.Request.Context(), customerID, allocationID)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	writeJSON(c.Writer, http.StatusOK, dto.Events(events))
}

// Commit godoc
// @Summary Commit a held allocation
// @Description Converts an open hold into committed internal capacity after reserving a wallet charge outside any database transaction. The settle-or-release outcome is stored and delivered to the wallet asynchronously. External resource provisioning is asynchronous and is not awaited. Successful responses return status committed. Wallet decline is a sticky 422. Successful replay returns current allocation state (committed or allocated).
// @Tags allocations
// @Accept json
// @Produce json
// @Param allocationID path string true "Allocation ID"
// @Param Idempotency-Key header string true "Idempotency key"
// @Param X-Actor header string false "Actor recorded in the audit log" default(api)
// @Param request body dto.LifecycleRequest true "Owning customer"
// @Success 200 {object} dto.AllocationResponse
// @Header 200 {string} Idempotent-Replayed "true when this key already completed"
// @Header 200 {string} Location "Path of the allocation"
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 422 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 503 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/allocations/{allocationID}/commit [post]
func (h *AllocationHandler) Commit(c *gin.Context) { h.lifecycle(c, h.svc.Commit) }

// Cancel godoc
// @Summary Cancel a held allocation
// @Description Cancels an open hold and returns its reserved capacity. Repeating a successful call is idempotent.
// @Tags allocations
// @Accept json
// @Produce json
// @Param allocationID path string true "Allocation ID"
// @Param Idempotency-Key header string true "Idempotency key"
// @Param X-Actor header string false "Actor recorded in the audit log" default(api)
// @Param request body dto.LifecycleRequest true "Owning customer"
// @Success 200 {object} dto.AllocationResponse
// @Header 200 {string} Idempotent-Replayed "true when this key already completed"
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 503 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/allocations/{allocationID}/cancel [post]
func (h *AllocationHandler) Cancel(c *gin.Context) { h.lifecycle(c, h.svc.Cancel) }

// Release godoc
// @Summary Release committed capacity
// @Description Returns allocated capacity to internal pools after the trusted caller confirms the external resource was destroyed. Performs internal capacity accounting only; does not call an external deprovisioning API. Release of a committed allocation is limited to wallet, resource-service, reconciliation, and provisioning recovery. Repeating a successful call is idempotent.
// @Tags allocations
// @Accept json
// @Produce json
// @Param allocationID path string true "Allocation ID"
// @Param Idempotency-Key header string true "Idempotency key"
// @Param X-Actor header string false "Actor recorded in the audit log" default(api)
// @Param request body dto.LifecycleRequest true "Owning customer"
// @Success 200 {object} dto.AllocationResponse
// @Header 200 {string} Idempotent-Replayed "true when this key already completed"
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 503 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/allocations/{allocationID}/release [post]
func (h *AllocationHandler) Release(c *gin.Context) { h.lifecycle(c, h.svc.Release) }

// InternalRelease godoc
// @Summary Release an allocation for an internal caller
// @Description Same body and idempotency key as the customer release route. X-Actor must be wallet or resource-service. Those actors may release a committed allocation.
// @Tags allocations
// @Accept json
// @Produce json
// @Param allocationID path string true "Allocation ID"
// @Param Idempotency-Key header string true "Idempotency key"
// @Param X-Actor header string true "wallet or resource-service"
// @Param request body dto.LifecycleRequest true "Owning customer"
// @Success 200 {object} dto.AllocationResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Router /internal/allocations/{allocationID}/release [post]
func (h *AllocationHandler) InternalRelease(c *gin.Context) {
	actor := c.GetHeader("X-Actor")
	if actor != ports.ActorWallet && actor != ports.ActorResourceService {
		writeErr(c, h.log, model.ErrInternalActor)
		return
	}
	h.lifecycle(c, h.svc.Release)
}

func (h *AllocationHandler) lifecycle(c *gin.Context, fn func(context.Context, ports.LifecycleInput) (ports.Result, error)) {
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
	res, err := fn(c.Request.Context(), ports.LifecycleInput{
		AllocationID:   allocationID,
		CustomerID:     customerID,
		IdempotencyKey: idempotencyKey,
		Call:           callFrom(c),
	})
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	writeResult(c.Writer, res)
}

// ListAllocations godoc
// @Summary List customer allocations
// @Description Returns persisted customer allocation history in newest-first order with non-locking keyset pagination. Overdue holds remain held until a lifecycle operation or sweeper persists expiration. Cursors are versioned and bound to customer and status filters.
// @Tags allocations
// @Produce json
// @Param customerID path string true "Customer ID"
// @Param status query string false "Allocation status" Enums(held, committed, allocated, cancelled, expired, released)
// @Param cursor query string false "Pagination cursor"
// @Param limit query int false "Page size, default 50 and maximum 200"
// @Success 200 {object} dto.AllocationPageResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/customers/{customerID}/allocations [get]
func (h *AllocationHandler) ListAllocations(c *gin.Context) {
	customerID, err := requireCustomerID(pathValue(c, "customerID"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	status := c.Query("status")
	if status != "" && !model.Status(status).Valid() {
		writeErr(c, h.log, model.ErrUnknownStatus)
		return
	}

	rawLimit, hasLimit := c.GetQuery("limit")
	limit, err := pageLimit(rawLimit, hasLimit)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}

	page, err := h.svc.ListAllocations(c.Request.Context(), customerID, status, c.Query("cursor"), limit)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	writeJSON(c.Writer, http.StatusOK, dto.AllocationPage(page))
}

// GetByClientRequest godoc
// @Summary Find an allocation by client request ID
// @Description Recovers a persisted allocation when the original reservation response was lost, independently of idempotency-record retention. A 404 can also mean the reservation is still in progress; retry the original POST with the same customer ID, Idempotency-Key, client request ID, and payload.
// @Tags allocations
// @Produce json
// @Param customerID path string true "Customer ID"
// @Param clientRequestID path string true "Client request ID"
// @Success 200 {object} dto.AllocationResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Failure 504 {object} dto.ErrorResponse
// @Router /v1/customers/{customerID}/client-requests/{clientRequestID} [get]
func (h *AllocationHandler) GetByClientRequest(c *gin.Context) {
	customerID, err := requireCustomerID(pathValue(c, "customerID"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}
	clientRequestID, err := requireClientRequestID(pathValue(c, "clientRequestID"))
	if err != nil {
		writeErr(c, h.log, err)
		return
	}

	snapshot, err := h.svc.GetByClientRequest(c.Request.Context(), customerID, clientRequestID)
	if err != nil {
		writeErr(c, h.log, err)
		return
	}

	writeJSON(c.Writer, http.StatusOK, dto.Allocation(snapshot.Allocation, snapshot.ProductCode))
}
