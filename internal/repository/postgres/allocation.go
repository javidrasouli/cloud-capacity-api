package postgres

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
	"github.com/javidrasouli/cloud-capacity-api/pkg/idgen"
)

type AllocationRepository struct {
	RepositoryBase
}

func NewAllocationRepository(db *gorm.DB) *AllocationRepository {
	return &AllocationRepository{RepositoryBase: NewRepositoryBase(db)}
}

func (r *AllocationRepository) InsertHeld(ctx context.Context, tx *gorm.DB, alloc model.Allocation, holdTTL time.Duration) (model.Allocation, error) {
	resources, err := json.Marshal(alloc.Lines)
	if err != nil {
		return model.Allocation{}, err
	}

	var clientRequestID interface{}
	if alloc.ClientRequestID != "" {
		clientRequestID = alloc.ClientRequestID
	}

	id := idgen.New()
	values := map[string]interface{}{
		"id":                id,
		"customer_id":       alloc.CustomerID,
		"product_id":        alloc.ProductID,
		"region_id":         alloc.RegionID,
		"quantity":          alloc.Quantity,
		"status":            string(alloc.Status),
		"client_request_id": clientRequestID,
		"resources":         gorm.Expr("?::jsonb", resources),
		"expires_at":        gorm.Expr("NOW() + (? * interval '1 second')", holdTTL.Seconds()),
	}
	if alloc.Metadata != nil {
		meta, err := json.Marshal(alloc.Metadata)
		if err != nil {
			return model.Allocation{}, err
		}
		values["metadata"] = gorm.Expr("?::jsonb", meta)
	}

	err = tx.WithContext(ctx).Model(&AllocationRow{}).Create(values).Error
	if err != nil {
		return model.Allocation{}, mapWrite(err)
	}

	var row AllocationRow
	err = tx.WithContext(ctx).First(&row, "id = ?", id).Error
	if err != nil {
		return model.Allocation{}, mapRead(err)
	}
	return allocFromRow(row)
}

func (r *AllocationRepository) GetForUpdate(ctx context.Context, tx *gorm.DB, id string) (model.Allocation, error) {
	var row AllocationRow
	err := forUpdate(tx.WithContext(ctx)).First(&row, "id = ?", id).Error
	if err != nil {
		return model.Allocation{}, mapRead(err)
	}
	return allocFromRow(row)
}

func (r *AllocationRepository) GetOwnedForUpdate(ctx context.Context, tx *gorm.DB, customerID, allocationID string) (model.Allocation, error) {
	var row AllocationRow
	err := forUpdate(tx.WithContext(ctx)).
		Where("id = ? AND customer_id = ?", allocationID, customerID).
		First(&row).Error
	if err != nil {
		return model.Allocation{}, mapRead(err)
	}
	return allocFromRow(row)
}

func (r *AllocationRepository) Save(ctx context.Context, tx *gorm.DB, alloc model.Allocation, previous model.Status) error {
	nextRetry := interface{}(alloc.NextRetryAt)
	if previous == model.StatusHeld && alloc.Status == model.StatusCommitted {
		nextRetry = gorm.Expr("NOW()")
	}

	res := tx.WithContext(ctx).Model(&AllocationRow{}).
		Where("id = ? AND status = ?", alloc.ID, string(previous)).
		Updates(map[string]interface{}{
			"status":               string(alloc.Status),
			"updated_at":           gorm.Expr("NOW()"),
			"external_resource_id": nullStr(alloc.ExternalResourceID),
			"provision_attempts":   alloc.ProvisionAttempts,
			"next_retry_at":        nextRetry,
			"last_provision_error": nullStr(alloc.LastProvisionError),
			"lease_until":          alloc.LeaseUntil,
			"lease_token":          nullStr(alloc.LeaseToken),
			"provisioned_at":       alloc.ProvisionedAt,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ports.ErrBusy
	}
	return nil
}

func nullStr(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

func (r *AllocationRepository) FindByClientRequest(ctx context.Context, tx *gorm.DB, customerID, clientRequestID string) (model.Allocation, error) {
	var row AllocationRow
	err := forUpdate(tx.WithContext(ctx)).
		Where("customer_id = ? AND client_request_id = ?", customerID, clientRequestID).
		First(&row).Error
	if err != nil {
		return model.Allocation{}, mapRead(err)
	}
	return allocFromRow(row)
}

func (r *AllocationRepository) ListDueHolds(ctx context.Context, limit int, after *ports.DueHold) ([]ports.DueHold, error) {
	if limit <= 0 {
		limit = 1
	}
	q := r.DB.WithContext(ctx).Model(&AllocationRow{}).
		Select("id, expires_at").
		Where("status = ? AND expires_at <= NOW()", string(model.StatusHeld))
	if after != nil {
		q = q.Where("(expires_at > ?) OR (expires_at = ? AND id > ?)", after.ExpiresAt, after.ExpiresAt, after.ID)
	}
	q = q.Order("expires_at, id").Limit(limit)
	var rows []struct {
		ID        string
		ExpiresAt time.Time
	}
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ports.DueHold, len(rows))
	for i, row := range rows {
		out[i] = ports.DueHold{ID: row.ID, ExpiresAt: row.ExpiresAt}
	}
	return out, nil
}

func (r *AllocationRepository) ClaimPendingProvisioning(ctx context.Context, tx *gorm.DB, leaseDuration time.Duration, limit int) ([]model.Allocation, error) {
	if limit <= 0 {
		limit = 1
	}
	leaseSecs := leaseDuration.Seconds()
	leaseToken := idgen.New()
	var claimed []AllocationRow
	err := tx.WithContext(ctx).Raw(`
		WITH due AS (
			SELECT id
			FROM allocations
			WHERE status = 'committed'
			  AND next_retry_at IS NOT NULL
			  AND next_retry_at <= NOW()
			  AND (lease_until IS NULL OR lease_until <= NOW())
			ORDER BY next_retry_at, id
			FOR UPDATE SKIP LOCKED
			LIMIT ?
		)
		UPDATE allocations a
		SET lease_until = NOW() + (? * interval '1 second'),
		    lease_token = ?,
		    updated_at = NOW()
		FROM due
		WHERE a.id = due.id
		RETURNING a.*
	`, limit, leaseSecs, leaseToken).Scan(&claimed).Error
	if err != nil {
		return nil, err
	}
	out := make([]model.Allocation, 0, len(claimed))
	for _, row := range claimed {
		alloc, err := allocFromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, alloc)
	}
	return out, nil
}

func (r *AllocationRepository) IsHoldDue(ctx context.Context, tx *gorm.DB, id string) (bool, error) {
	var due bool
	err := tx.WithContext(ctx).Model(&AllocationRow{}).
		Where("id = ?", id).
		Select("status = ? AND expires_at <= NOW()", string(model.StatusHeld)).
		Scan(&due).Error
	if err != nil {
		return false, err
	}
	return due, nil
}

func (r *AllocationRepository) MarkAllocated(ctx context.Context, tx *gorm.DB, id, leaseToken, externalID string) error {
	res := tx.WithContext(ctx).Model(&AllocationRow{}).
		Where("id = ? AND status = ? AND lease_token = ?", id, string(model.StatusCommitted), leaseToken).
		Updates(map[string]interface{}{
			"status":               string(model.StatusAllocated),
			"external_resource_id": externalID,
			"provisioned_at":       gorm.Expr("NOW()"),
			"next_retry_at":        nil,
			"last_provision_error": nil,
			"lease_until":          nil,
			"lease_token":          nil,
			"updated_at":           gorm.Expr("NOW()"),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ports.ErrBusy
	}
	return nil
}

func (r *AllocationRepository) ScheduleProvisionRetry(ctx context.Context, tx *gorm.DB, id, leaseToken, errMsg string, retryAfter time.Duration) error {
	errMsg = model.TruncateErr(errMsg, 1024)
	res := tx.WithContext(ctx).Model(&AllocationRow{}).
		Where("id = ? AND status = ? AND lease_token = ?", id, string(model.StatusCommitted), leaseToken).
		Updates(map[string]interface{}{
			"next_retry_at":        gorm.Expr("NOW() + (? * interval '1 second')", retryAfter.Seconds()),
			"last_provision_error": errMsg,
			"lease_until":          nil,
			"lease_token":          nil,
			"provision_attempts":   gorm.Expr("provision_attempts + 1"),
			"updated_at":           gorm.Expr("NOW()"),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ports.ErrBusy
	}
	return nil
}

func (r *AllocationRepository) StopProvisionRetries(ctx context.Context, tx *gorm.DB, id, leaseToken, errMsg string) error {
	errMsg = model.TruncateErr(errMsg, 1024)
	res := tx.WithContext(ctx).Model(&AllocationRow{}).
		Where("id = ? AND status = ? AND lease_token = ?", id, string(model.StatusCommitted), leaseToken).
		Updates(map[string]interface{}{
			"next_retry_at":        nil,
			"last_provision_error": errMsg,
			"lease_until":          nil,
			"lease_token":          nil,
			"provision_attempts":   gorm.Expr("provision_attempts + 1"),
			"updated_at":           gorm.Expr("NOW()"),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ports.ErrBusy
	}
	return nil
}

func (r *AllocationRepository) ListAllocatedPage(ctx context.Context, afterID string, limit int) ([]model.Allocation, error) {
	if limit <= 0 {
		limit = 1
	}
	q := r.DB.WithContext(ctx).Model(&AllocationRow{}).
		Where("status = ?", string(model.StatusAllocated))
	if afterID != "" {
		q = q.Where("id > ?", afterID)
	}
	q = q.Order("id").Limit(limit)
	var rows []AllocationRow
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]model.Allocation, 0, len(rows))
	for _, row := range rows {
		a, err := allocFromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func (r *AllocationRepository) ExistsByClientRequest(ctx context.Context, tx *gorm.DB, customerID, clientRequestID string) (bool, error) {
	var count int64
	err := tx.WithContext(ctx).Model(&AllocationRow{}).
		Where("customer_id = ? AND client_request_id = ?", customerID, clientRequestID).
		Count(&count).Error
	return count > 0, err
}

func (r *AllocationRepository) NextWalletAttempt(ctx context.Context, customerID, allocationID string) (int, error) {
	var rows []struct {
		WalletAttempt int `gorm:"column:wallet_attempt"`
	}
	err := r.DB.WithContext(ctx).Raw(`
		UPDATE allocations
		SET wallet_attempt = wallet_attempt + 1,
		    updated_at = NOW()
		WHERE id = ? AND customer_id = ? AND status = 'held'
		RETURNING wallet_attempt
	`, allocationID, customerID).Scan(&rows).Error
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return rows[0].WalletAttempt, nil
}
