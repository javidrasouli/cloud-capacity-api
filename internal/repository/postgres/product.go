package postgres

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

type ProductRepository struct {
	RepositoryBase
}

func NewProductRepository(db *gorm.DB) *ProductRepository {
	return &ProductRepository{RepositoryBase: NewRepositoryBase(db)}
}

func (r *ProductRepository) Insert(ctx context.Context, product model.Product) error {
	tx, err := r.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := insertProduct(ctx, tx, product); err != nil {
		return err
	}

	return r.CommitTx(tx)
}

func (r *ProductRepository) InsertWithTx(ctx context.Context, tx *gorm.DB, product model.Product) error {
	return insertProduct(ctx, tx, product)
}

func insertProduct(ctx context.Context, tx *gorm.DB, product model.Product) error {
	reqs, err := json.Marshal(product.Requirements)
	if err != nil {
		return err
	}

	row := ProductRow{
		ID: product.ID, Code: product.Code, Name: product.Name, RegionID: product.RegionID,
		Requirements: reqs, SalesLimit: product.SalesLimit,
		HoldTTLNs: product.HoldTTL.Nanoseconds(), Active: product.Active,
	}
	if err := mapWrite(tx.WithContext(ctx).Create(&row).Error); err != nil {
		return err
	}

	return mapWrite(tx.WithContext(ctx).Create(&ProductSalesRow{ProductID: product.ID, Count: 0}).Error)
}

func (r *ProductRepository) Get(ctx context.Context, id string) (model.Product, error) {
	return productGet(ctx, r.DB, id)
}

func (r *ProductRepository) GetWithTx(ctx context.Context, tx *gorm.DB, id string) (model.Product, error) {
	return productGet(ctx, tx, id)
}

func productGet(ctx context.Context, db *gorm.DB, id string) (model.Product, error) {
	var row ProductRow
	if err := db.WithContext(ctx).First(&row, "id = ?", id).Error; err != nil {
		return model.Product{}, mapRead(err)
	}
	return productFromRow(row)
}

func (r *ProductRepository) ListIDs(ctx context.Context, tx *gorm.DB, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	var found []string
	err := tx.WithContext(ctx).Model(&ProductRow{}).Where("id IN ?", ids).Pluck("id", &found).Error
	return found, err
}

func (r *ProductRepository) List(ctx context.Context, regionID string) ([]model.Product, error) {
	q := r.DB.WithContext(ctx).Order("id")
	if regionID != "" {
		q = q.Where("region_id = ?", regionID)
	}
	var rows []ProductRow
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]model.Product, 0, len(rows))
	for _, row := range rows {
		p, err := productFromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (r *ProductRepository) SavePolicy(ctx context.Context, tx *gorm.DB, product model.Product) error {
	res := tx.WithContext(ctx).Model(&ProductRow{}).Where("id = ?", product.ID).
		Updates(map[string]interface{}{
			"name": product.Name, "sales_limit": product.SalesLimit,
			"hold_ttl_ns": product.HoldTTL.Nanoseconds(), "active": product.Active,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ports.ErrNotFound
	}
	return nil
}

func (r *ProductRepository) LockSales(ctx context.Context, tx *gorm.DB, productID string) (int, error) {
	var row ProductSalesRow
	err := forUpdate(tx.WithContext(ctx)).First(&row, "product_id = ?", productID).Error
	if err != nil {
		return 0, mapRead(err)
	}
	return row.Count, nil
}

func (r *ProductRepository) Sales(ctx context.Context, productID string) (int, error) {
	return productSales(ctx, r.DB, productID)
}

func productSales(ctx context.Context, db *gorm.DB, productID string) (int, error) {
	var row ProductSalesRow
	err := db.WithContext(ctx).First(&row, "product_id = ?", productID).Error
	if err != nil {
		return 0, mapRead(err)
	}
	return row.Count, nil
}

func (r *ProductRepository) AddSales(ctx context.Context, tx *gorm.DB, productID string, delta int, limit *int) error {
	q := tx.WithContext(ctx).Model(&ProductSalesRow{}).Where("product_id = ?", productID).
		Where("count + ? >= 0", delta)
	if delta > 0 && limit != nil {
		q = q.Where("count + ? <= ?", delta, *limit)
	}
	res := q.Update("count", gorm.Expr("count + ?", delta))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 1 {
		return nil
	}
	if delta < 0 {
		return model.ErrProductSalesUnderflow.WithArgs(productID)
	}
	if limit != nil {
		return model.ErrSalesLimitReached.WithArgs(productID, *limit, delta)
	}
	return ports.ErrBusy
}
