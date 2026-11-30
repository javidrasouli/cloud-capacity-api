package postgres

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

type IdempotencyRepository struct {
	RepositoryBase
}

func NewIdempotencyRepository(db *gorm.DB) *IdempotencyRepository {
	return &IdempotencyRepository{RepositoryBase: NewRepositoryBase(db)}
}

func (r *IdempotencyRepository) Claim(ctx context.Context, tx *gorm.DB, customerID, key, hash string, ttl time.Duration) (ports.IdempotencyClaim, error) {
	res := tx.WithContext(ctx).
		Where("customer_id = ? AND idem_key = ? AND expires_at <= NOW()", customerID, key).
		Delete(&IdempotencyRow{})
	if res.Error != nil {
		return ports.IdempotencyClaim{}, res.Error
	}

	res = tx.WithContext(ctx).Model(&IdempotencyRow{}).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(map[string]any{
			"customer_id":  customerID,
			"idem_key":     key,
			"request_hash": hash,
			"http_status":  0,
			"response":     gorm.Expr("'null'::jsonb"),
			"complete":     false,
			"expires_at":   gorm.Expr("NOW() + (? * interval '1 second')", ttl.Seconds()),
		})
	if res.Error != nil {
		return ports.IdempotencyClaim{}, res.Error
	}
	if res.RowsAffected == 1 {
		return ports.IdempotencyClaim{
			Fresh: true,
			Record: ports.IdempotencyRecord{
				CustomerID: customerID, Key: key, RequestHash: hash,
			},
		}, nil
	}

	rec, err := r.lock(ctx, tx, customerID, key)
	if errors.Is(err, ports.ErrNotFound) {
		return ports.IdempotencyClaim{}, ports.ErrBusy
	}
	if err != nil {
		return ports.IdempotencyClaim{}, err
	}
	if rec.RequestHash != hash {
		return ports.IdempotencyClaim{}, model.ErrIdempotencyConflict
	}
	return ports.IdempotencyClaim{Fresh: !rec.Complete, Record: rec}, nil
}

func (r *IdempotencyRepository) lock(ctx context.Context, tx *gorm.DB, customerID, key string) (ports.IdempotencyRecord, error) {
	var row IdempotencyRow
	err := forUpdate(tx.WithContext(ctx)).
		Where("customer_id = ? AND idem_key = ?", customerID, key).
		First(&row).Error
	if err != nil {
		return ports.IdempotencyRecord{}, mapRead(err)
	}
	return idemFromRow(row), nil
}

func (r *IdempotencyRepository) Complete(ctx context.Context, tx *gorm.DB, record ports.IdempotencyRecord) error {
	body := record.Body
	if len(body) == 0 {
		body = []byte("null")
	}
	var alloc interface{}
	if record.AllocationID != "" {
		alloc = record.AllocationID
	}
	res := tx.WithContext(ctx).Model(&IdempotencyRow{}).
		Where("customer_id = ? AND idem_key = ? AND complete = false", record.CustomerID, record.Key).
		Updates(map[string]interface{}{
			"http_status": record.HTTPStatus, "response": body,
			"allocation_id": alloc, "complete": true,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ports.ErrBusy
	}
	return nil
}

func (r *IdempotencyRepository) DeleteExpired(ctx context.Context, tx *gorm.DB, limit int) (int, error) {
	if limit <= 0 {
		return 0, nil
	}
	var rows []IdempotencyRow
	err := forUpdate(tx.WithContext(ctx)).
		Where("expires_at <= NOW()").
		Order("expires_at, customer_id, idem_key").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	n := 0
	for _, row := range rows {
		res := tx.WithContext(ctx).
			Where("customer_id = ? AND idem_key = ?", row.CustomerID, row.IdemKey).
			Delete(&IdempotencyRow{})
		if res.Error != nil {
			return n, res.Error
		}
		n += int(res.RowsAffected)
	}
	return n, nil
}

func idemFromRow(row IdempotencyRow) ports.IdempotencyRecord {
	rec := ports.IdempotencyRecord{
		CustomerID: row.CustomerID, Key: row.IdemKey, RequestHash: row.RequestHash,
		HTTPStatus: row.HTTPStatus, Body: row.Response, Complete: row.Complete,
		CreatedAt: row.CreatedAt.UTC(), ExpiresAt: row.ExpiresAt.UTC(),
	}
	if row.AllocationID != nil {
		rec.AllocationID = *row.AllocationID
	}
	return rec
}
