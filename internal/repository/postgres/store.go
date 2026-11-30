package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

type Store struct {
	RepositoryBase
}

func Open(ctx context.Context, dsn string) (*Store, error) {
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		// 1000 rows stays under Postgres' 65535-parameter limit for these inserts.
		CreateBatchSize: 1000,
	})
	if err != nil {
		return nil, err
	}
	if err := traceDB(db); err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(32)
	sqlDB.SetMaxIdleConns(32)
	sqlDB.SetConnMaxLifetime(time.Hour)
	if err := sqlDB.PingContext(ctx); err != nil {
		return nil, err
	}
	return &Store{RepositoryBase: NewRepositoryBase(db)}, nil
}

func traceDB(db *gorm.DB) error {
	tracer := otel.Tracer("github.com/javidrasouli/cloud-capacity-api/internal/repository/postgres")
	start := func(name string) func(*gorm.DB) {
		return func(tx *gorm.DB) {
			parent := tx.Statement.Context
			if parent == nil {
				parent = context.Background()
			}
			ctx, span := tracer.Start(parent, name, trace.WithSpanKind(trace.SpanKindClient))
			tx.InstanceSet("otel-parent", parent)
			tx.InstanceSet("otel-span", span)
			tx.Statement.Context = ctx
		}
	}
	finish := func(tx *gorm.DB) {
		if parent, ok := tx.InstanceGet("otel-parent"); ok {
			if ctx, ok := parent.(context.Context); ok {
				tx.Statement.Context = ctx
			}
		}
		value, ok := tx.InstanceGet("otel-span")
		if !ok {
			return
		}
		span, ok := value.(trace.Span)
		if !ok {
			return
		}
		if tx.Statement.SQL.Len() > 0 {
			span.SetAttributes(attribute.String("db.statement", tx.Statement.SQL.String()))
		}
		if tx.Error != nil && !errors.Is(tx.Error, gorm.ErrRecordNotFound) {
			span.RecordError(tx.Error)
			span.SetStatus(codes.Error, tx.Error.Error())
		}
		span.End()
	}

	if err := db.Callback().Create().Before("gorm:create").Register("otel:before:db.create", start("db.create")); err != nil {
		return err
	}
	if err := db.Callback().Create().After("gorm:create").Register("otel:after:db.create", finish); err != nil {
		return err
	}
	if err := db.Callback().Query().Before("gorm:query").Register("otel:before:db.query", start("db.query")); err != nil {
		return err
	}
	if err := db.Callback().Query().After("gorm:query").Register("otel:after:db.query", finish); err != nil {
		return err
	}
	if err := db.Callback().Update().Before("gorm:update").Register("otel:before:db.update", start("db.update")); err != nil {
		return err
	}
	if err := db.Callback().Update().After("gorm:update").Register("otel:after:db.update", finish); err != nil {
		return err
	}
	if err := db.Callback().Delete().Before("gorm:delete").Register("otel:before:db.delete", start("db.delete")); err != nil {
		return err
	}
	if err := db.Callback().Delete().After("gorm:delete").Register("otel:after:db.delete", finish); err != nil {
		return err
	}
	if err := db.Callback().Row().Before("gorm:row").Register("otel:before:db.row", start("db.row")); err != nil {
		return err
	}
	if err := db.Callback().Row().After("gorm:row").Register("otel:after:db.row", finish); err != nil {
		return err
	}
	if err := db.Callback().Raw().Before("gorm:raw").Register("otel:before:db.raw", start("db.raw")); err != nil {
		return err
	}
	if err := db.Callback().Raw().After("gorm:raw").Register("otel:after:db.raw", finish); err != nil {
		return err
	}
	return nil
}

func (s *Store) Close() error {
	sqlDB, err := s.DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

func (s *Store) ReadAllocation(ctx context.Context, customerID, allocationID string) (ports.AllocationSnapshot, error) {
	return readAllocation(ctx, s.DB, customerID, allocationID)
}

func (s *Store) ReadAllocationByClientRequest(ctx context.Context, customerID, clientRequestID string) (ports.AllocationSnapshot, error) {
	return readAllocationByClientRequest(ctx, s.DB, customerID, clientRequestID)
}

func (s *Store) ReadAllocationList(ctx context.Context, filter ports.AllocationFilter) ([]ports.AllocationSnapshot, error) {
	var count int64
	err := s.DB.WithContext(ctx).Model(&CustomerRow{}).Where("id = ?", filter.CustomerID).Count(&count).Error
	if err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, ports.ErrNotFound
	}
	return readAllocationList(ctx, s.DB, filter)
}

func (s *Store) ReadIdempotency(ctx context.Context, customerID, key string) (ports.IdempotencyRecord, error) {
	var row IdempotencyRow
	err := s.DB.WithContext(ctx).
		Where("customer_id = ? AND idem_key = ? AND expires_at > NOW()", customerID, key).
		First(&row).Error
	if err != nil {
		return ports.IdempotencyRecord{}, mapRead(err)
	}
	return idemFromRow(row), nil
}

func (s *Store) ReadCustomerSnapshot(ctx context.Context, customerID string) (model.Customer, model.Contract, error) {
	tx := s.DB.WithContext(ctx).Begin(&sql.TxOptions{
		Isolation: sql.LevelRepeatableRead,
		ReadOnly:  true,
	})
	if tx.Error != nil {
		return model.Customer{}, model.Contract{}, tx.Error
	}
	defer tx.Rollback()

	var row CustomerRow
	if err := tx.WithContext(ctx).First(&row, "id = ?", customerID).Error; err != nil {
		return model.Customer{}, model.Contract{}, mapRead(err)
	}

	contract, err := loadContract(ctx, tx, customerID)
	if err != nil {
		return model.Customer{}, model.Contract{}, err
	}

	if err := s.CommitTx(tx); err != nil {
		return model.Customer{}, model.Contract{}, err
	}
	return model.Customer{ID: row.ID, Name: row.Name}, contract, nil
}

func (s *Store) ReadCapacitySnapshot(ctx context.Context, f ports.CapacityFilter) (ports.CapacitySnapshot, error) {
	tx := s.DB.WithContext(ctx).Begin(&sql.TxOptions{
		Isolation: sql.LevelRepeatableRead,
		ReadOnly:  true,
	})
	if tx.Error != nil {
		return ports.CapacitySnapshot{}, tx.Error
	}
	defer tx.Rollback()

	snap, err := readCapacitySnapshot(ctx, tx, f)
	if err != nil {
		return ports.CapacitySnapshot{}, err
	}

	if err := s.CommitTx(tx); err != nil {
		return ports.CapacitySnapshot{}, err
	}
	return snap, nil
}

func readAllocation(ctx context.Context, db *gorm.DB, customerID, allocationID string) (ports.AllocationSnapshot, error) {
	type row struct {
		AllocationRow
		ProductCode string `gorm:"column:code"`
		HoldDue     bool   `gorm:"column:hold_due"`
	}
	var r row
	err := db.WithContext(ctx).Table("allocations a").
		Select("a.*, p.code, (a.status = ? AND a.expires_at <= NOW()) AS hold_due", string(model.StatusHeld)).
		Joins("JOIN products p ON p.id = a.product_id").
		Where("a.id = ? AND a.customer_id = ?", allocationID, customerID).
		First(&r).Error
	if err != nil {
		return ports.AllocationSnapshot{}, mapRead(err)
	}
	alloc, err := allocFromRow(r.AllocationRow)
	if err != nil {
		return ports.AllocationSnapshot{}, err
	}
	return ports.AllocationSnapshot{Allocation: alloc, ProductCode: r.ProductCode, HoldDue: r.HoldDue}, nil
}

func readAllocationByClientRequest(ctx context.Context, db *gorm.DB, customerID, clientRequestID string) (ports.AllocationSnapshot, error) {
	type row struct {
		AllocationRow
		ProductCode string `gorm:"column:code"`
		HoldDue     bool   `gorm:"column:hold_due"`
	}
	var r row
	err := db.WithContext(ctx).Table("allocations a").
		Select("a.*, p.code, (a.status = ? AND a.expires_at <= NOW()) AS hold_due", string(model.StatusHeld)).
		Joins("JOIN products p ON p.id = a.product_id").
		Where("a.customer_id = ? AND a.client_request_id = ? AND a.client_request_id <> ''",
			customerID, clientRequestID).
		First(&r).Error
	if err != nil {
		return ports.AllocationSnapshot{}, mapRead(err)
	}
	alloc, err := allocFromRow(r.AllocationRow)
	if err != nil {
		return ports.AllocationSnapshot{}, err
	}
	return ports.AllocationSnapshot{Allocation: alloc, ProductCode: r.ProductCode, HoldDue: r.HoldDue}, nil
}

func readAllocationList(ctx context.Context, db *gorm.DB, filter ports.AllocationFilter) ([]ports.AllocationSnapshot, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	q := db.WithContext(ctx).Table("allocations a").
		Select("a.*, p.code").
		Joins("JOIN products p ON p.id = a.product_id").
		Where("a.customer_id = ?", filter.CustomerID)
	if filter.Status != "" {
		q = q.Where("a.status = ?", string(filter.Status))
	}
	if filter.HasCursor {
		q = q.Where("(a.created_at, a.id) < (?, ?)", filter.CursorTime, filter.CursorID)
	}
	q = q.Order("a.created_at DESC, a.id DESC").Limit(limit)
	var rows []struct {
		AllocationRow
		ProductCode string `gorm:"column:code"`
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ports.AllocationSnapshot, 0, len(rows))
	for _, row := range rows {
		alloc, err := allocFromRow(row.AllocationRow)
		if err != nil {
			return nil, err
		}
		out = append(out, ports.AllocationSnapshot{Allocation: alloc, ProductCode: row.ProductCode})
	}
	return out, nil
}
