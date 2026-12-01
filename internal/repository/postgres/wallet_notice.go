package postgres

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

type WalletNoticeRepository struct {
	RepositoryBase
}

func NewWalletNoticeRepository(db *gorm.DB) *WalletNoticeRepository {
	return &WalletNoticeRepository{RepositoryBase: NewRepositoryBase(db)}
}

func (r *WalletNoticeRepository) UpsertCommitted(ctx context.Context, tx *gorm.DB, allocationID string, attempt int) error {
	return tx.WithContext(ctx).Exec(`
		INSERT INTO wallet_notices (allocation_id, outcome, attempt, deliver_at, attempts)
		VALUES (?, ?, ?, NOW(), 0)
		ON CONFLICT (allocation_id) DO UPDATE
		SET outcome = EXCLUDED.outcome,
		    attempt = EXCLUDED.attempt,
		    deliver_at = EXCLUDED.deliver_at,
		    delivered_at = NULL,
		    attempts = 0
		WHERE wallet_notices.delivered_at IS NULL
		   OR wallet_notices.outcome IS DISTINCT FROM EXCLUDED.outcome
		   OR wallet_notices.attempt IS DISTINCT FROM EXCLUDED.attempt
	`, allocationID, ports.WalletOutcomeCommitted, attempt).Error
}

func (r *WalletNoticeRepository) UpsertRollback(ctx context.Context, tx *gorm.DB, allocationID string, attempt int, delay time.Duration) error {
	return tx.WithContext(ctx).Exec(`
		INSERT INTO wallet_notices (allocation_id, outcome, attempt, deliver_at, attempts)
		VALUES (?, ?, ?, NOW() + (? * interval '1 second'), 0)
		ON CONFLICT (allocation_id) DO UPDATE
		SET outcome = EXCLUDED.outcome,
		    attempt = EXCLUDED.attempt,
		    deliver_at = EXCLUDED.deliver_at,
		    delivered_at = NULL,
		    attempts = 0
		WHERE wallet_notices.outcome <> 'committed'
	`, allocationID, ports.WalletOutcomeRolledBack, attempt, delay.Seconds()).Error
}

func (r *WalletNoticeRepository) ListDue(ctx context.Context, limit int) ([]ports.DueWalletNotice, error) {
	if limit <= 0 {
		limit = 1
	}
	var rows []struct {
		AllocationID  string `gorm:"column:allocation_id"`
		Outcome       string `gorm:"column:outcome"`
		Attempt       int    `gorm:"column:attempt"`
		Attempts      int    `gorm:"column:attempts"`
		Status        string `gorm:"column:status"`
		WalletAttempt int    `gorm:"column:wallet_attempt"`
	}
	err := r.DB.WithContext(ctx).Raw(`
		SELECT n.allocation_id, n.outcome, n.attempt, n.attempts, a.status, a.wallet_attempt
		FROM wallet_notices n
		JOIN allocations a ON a.id = n.allocation_id
		WHERE n.delivered_at IS NULL AND n.deliver_at <= NOW()
		ORDER BY n.deliver_at, n.allocation_id
		LIMIT ?
	`, limit).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]ports.DueWalletNotice, len(rows))
	for i, row := range rows {
		out[i] = ports.DueWalletNotice{
			AllocationID:  row.AllocationID,
			Outcome:       row.Outcome,
			Attempt:       row.Attempt,
			Attempts:      row.Attempts,
			Status:        model.Status(row.Status),
			WalletAttempt: row.WalletAttempt,
		}
	}
	return out, nil
}

func (r *WalletNoticeRepository) MarkDelivered(ctx context.Context, allocationID, outcome string, attempt int) error {
	return r.DB.WithContext(ctx).Exec(`
		UPDATE wallet_notices
		SET delivered_at = NOW()
		WHERE allocation_id = ? AND outcome = ? AND attempt = ? AND delivered_at IS NULL
	`, allocationID, outcome, attempt).Error
}

func (r *WalletNoticeRepository) Defer(ctx context.Context, allocationID, outcome string, attempt, attempts int, deliverAt time.Time) error {
	return r.DB.WithContext(ctx).Exec(`
		UPDATE wallet_notices
		SET attempts = ?,
		    deliver_at = ?
		WHERE allocation_id = ? AND outcome = ? AND attempt = ? AND delivered_at IS NULL
	`, attempts, deliverAt, allocationID, outcome, attempt).Error
}

func (r *WalletNoticeRepository) PromoteCommitted(ctx context.Context, allocationID string, attempt int) error {
	return r.DB.WithContext(ctx).Exec(`
		UPDATE wallet_notices
		SET outcome = ?,
		    attempt = ?,
		    deliver_at = NOW(),
		    delivered_at = NULL,
		    attempts = 0
		WHERE allocation_id = ? AND outcome = ? AND delivered_at IS NULL
	`, ports.WalletOutcomeCommitted, attempt, allocationID, ports.WalletOutcomeRolledBack).Error
}
