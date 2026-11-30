package postgres

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/pkg/idgen"
)

type AuditRepository struct {
	RepositoryBase
}

func NewAuditRepository(db *gorm.DB) *AuditRepository {
	return &AuditRepository{RepositoryBase: NewRepositoryBase(db)}
}

func (r *AuditRepository) Append(ctx context.Context, tx *gorm.DB, event model.AuditEvent) error {
	detail, err := json.Marshal(event.Detail)
	if err != nil {
		return err
	}
	if event.Detail == nil {
		detail = []byte(`{}`)
	}

	var allocationID interface{}
	if event.AllocationID != "" {
		allocationID = event.AllocationID
	}
	var customerID interface{}
	if event.CustomerID != "" {
		customerID = event.CustomerID
	}

	return tx.WithContext(ctx).Model(&AuditRow{}).Create(map[string]interface{}{
		"id":            idgen.New(),
		"allocation_id": allocationID,
		"customer_id":   customerID,
		"event_type":    event.Type,
		"actor":         event.Actor,
		"at":            gorm.Expr("NOW()"),
		"detail":        gorm.Expr("?::jsonb", detail),
	}).Error
}

func (r *AuditRepository) ListByAllocation(ctx context.Context, allocationID string) ([]model.AuditEvent, error) {
	var rows []AuditRow
	err := r.DB.WithContext(ctx).Where("allocation_id = ?", allocationID).Order("at, id").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]model.AuditEvent, 0, len(rows))
	for _, row := range rows {
		var detail map[string]string
		if len(row.Detail) > 0 && string(row.Detail) != "null" {
			_ = json.Unmarshal(row.Detail, &detail)
		}
		ev := model.AuditEvent{
			ID: row.ID, Type: row.EventType, Actor: row.Actor, At: row.At.UTC(), Detail: detail,
		}
		if row.AllocationID != nil {
			ev.AllocationID = *row.AllocationID
		}
		if row.CustomerID != nil {
			ev.CustomerID = *row.CustomerID
		}
		out = append(out, ev)
	}
	return out, nil
}
