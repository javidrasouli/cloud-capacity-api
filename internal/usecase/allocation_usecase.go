package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"go.opentelemetry.io/otel"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/logger"
	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
	"github.com/javidrasouli/cloud-capacity-api/internal/telemetry"
)

var tracer = otel.Tracer("github.com/javidrasouli/cloud-capacity-api/internal/usecase")

type AllocationOptions struct {
	IdempotencyTTL  time.Duration
	HoldTTLOverride time.Duration
	Wallet          ports.WalletAuthorizer
	Notifier        ports.WalletNotifier
	Notices         ports.WalletNoticeRepository
	Metrics         *telemetry.Metrics
}

type AllocationUseCase struct {
	allocationsRepo ports.AllocationRepository
	idempotencyRepo ports.IdempotencyRepository
	auditRepo       ports.AuditRepository
	customersRepo   ports.CustomerRepository
	poolsRepo       ports.PoolRepository
	productsRepo    ports.ProductRepository
	regionsRepo     ports.RegionRepository
	queries         ports.AllocationQueries
	capacity        ports.CapacityReader
	idemTTL         time.Duration
	holdOverride    time.Duration
	wallet          ports.WalletAuthorizer
	notifier        ports.WalletNotifier
	notices         ports.WalletNoticeRepository
	metrics         *telemetry.Metrics
}

func NewAllocationUseCase(
	allocations ports.AllocationRepository,
	idempotency ports.IdempotencyRepository,
	audit ports.AuditRepository,
	customers ports.CustomerRepository,
	pools ports.PoolRepository,
	products ports.ProductRepository,
	regions ports.RegionRepository,
	queries ports.AllocationQueries,
	capacityReader ports.CapacityReader,
	opt AllocationOptions,
) *AllocationUseCase {
	return &AllocationUseCase{
		allocationsRepo: allocations,
		idempotencyRepo: idempotency,
		auditRepo:       audit,
		customersRepo:   customers,
		poolsRepo:       pools,
		productsRepo:    products,
		regionsRepo:     regions,
		queries:         queries,
		capacity:        capacityReader,
		idemTTL:         opt.IdempotencyTTL,
		holdOverride:    opt.HoldTTLOverride,
		wallet:          opt.Wallet,
		notifier:        opt.Notifier,
		notices:         opt.Notices,
		metrics:         opt.Metrics,
	}
}

func (uc *AllocationUseCase) recordAllocation(ctx context.Context, op string, res ports.Result, err error) {
	uc.metrics.RecordAllocation(ctx, op, allocationResult(res, err))
}

func allocationResult(res ports.Result, err error) string {
	if err != nil {
		if _, ok := model.ClientError(err); ok {
			return "rejected"
		}
		return "error"
	}
	if res.HTTPStatus >= 500 {
		return "error"
	}
	if res.HTTPStatus >= 400 {
		return "rejected"
	}
	return "success"
}

func (uc *AllocationUseCase) holdTTL(p model.Product) time.Duration {
	if uc.holdOverride > 0 {
		return uc.holdOverride
	}
	return p.HoldTTL
}

func (uc *AllocationUseCase) audit(ctx context.Context, tx *gorm.DB, alloc model.Allocation, eventType string, call ports.Call, detail map[string]string) error {
	actor := call.Actor
	if actor == "" {
		actor = "system"
	}

	if call.RequestID != "" {
		if detail == nil {
			detail = map[string]string{}
		}
		detail["request_id"] = call.RequestID
	}

	if err := uc.auditRepo.Append(ctx, tx, model.AuditEvent{
		AllocationID: alloc.ID,
		CustomerID:   alloc.CustomerID,
		Type:         eventType,
		Actor:        actor,
		Detail:       detail,
	}); err != nil {
		return repoError(err, "append audit event")
	}

	return nil
}

func (uc *AllocationUseCase) completeIdempotency(ctx context.Context, tx *gorm.DB, rec ports.IdempotencyRecord, status int, body []byte, allocationID string) error {
	rec.HTTPStatus = status
	rec.Body = body
	rec.AllocationID = allocationID
	rec.Complete = true
	if err := uc.idempotencyRepo.Complete(ctx, tx, rec); err != nil {
		return repoError(err, "complete idempotency record")
	}

	return nil
}

func (uc *AllocationUseCase) finishRefusal(ctx context.Context, tx *gorm.DB, rec ports.IdempotencyRecord, call ports.Call, customerID string, reason error, detail map[string]string) (ports.Result, error) {
	business, ok := model.ClientError(reason)
	if !ok {
		return ports.Result{}, reason
	}

	lang := call.Lang
	if lang == "" {
		lang = "fa"
	}
	resp, status := model.GetErrorResponse(business, lang)
	body, err := json.Marshal(resp)
	if err != nil {
		return ports.Result{}, err
	}

	recorded := map[string]string{}
	for key, value := range detail {
		recorded[key] = value
	}
	recorded["code"] = strconv.Itoa(business.ErrorCode)

	event := model.Allocation{CustomerID: customerID}
	if err := uc.audit(ctx, tx, event, model.EventRejected, call, recorded); err != nil {
		return ports.Result{}, err
	}

	if err := uc.completeIdempotency(ctx, tx, rec, status, body, event.ID); err != nil {
		return ports.Result{}, err
	}

	return ports.Result{HTTPStatus: status, Body: body}, nil
}

func hashOf(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

type requestIdentity struct {
	V               int               `json:"v"`
	Op              string            `json:"op"`
	CustomerID      string            `json:"customer_id"`
	ProductID       string            `json:"product_id,omitempty"`
	Quantity        int               `json:"quantity,omitempty"`
	ClientRequestID string            `json:"client_request_id,omitempty"`
	AllocationID    string            `json:"allocation_id,omitempty"`
	Metadata        map[string]string `json:"metadata,omitempty"`
}

func notFound(err, business error) error {
	if errors.Is(err, ports.ErrNotFound) {
		return business
	}
	return err
}

func repoError(err error, action string) error {
	if err == nil {
		return nil
	}

	var catalog model.ErrorType
	if errors.As(err, &catalog) || isRetryable(err) || errors.Is(err, ports.ErrDependencyUnavailable) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}

	logger.GetLogger().Error(action, zap.Error(err))
	return model.ErrInternalServerError
}

func (uc *AllocationUseCase) allocationBody(ctx context.Context, tx *gorm.DB, alloc model.Allocation) ([]byte, error) {
	product, err := uc.productsRepo.GetWithTx(ctx, tx, alloc.ProductID)
	if err != nil {
		return nil, repoError(err, "get product for allocation")
	}
	return allocationBodyBytes(alloc, product.Code)
}

func (uc *AllocationUseCase) Ready(ctx context.Context) error {
	if _, err := uc.regionsRepo.List(ctx); err != nil {
		return repoError(err, "readiness check")
	}

	return nil
}
