package postgres

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

type CustomerRepository struct {
	RepositoryBase
}

func NewCustomerRepository(db *gorm.DB) *CustomerRepository {
	return &CustomerRepository{RepositoryBase: NewRepositoryBase(db)}
}

func (r *CustomerRepository) Insert(ctx context.Context, customer model.Customer) error {
	return insertCustomer(ctx, r.DB, customer)
}

func (r *CustomerRepository) InsertWithTx(ctx context.Context, tx *gorm.DB, customer model.Customer) error {
	return insertCustomer(ctx, tx, customer)
}

func insertCustomer(ctx context.Context, db *gorm.DB, customer model.Customer) error {
	return mapWrite(db.WithContext(ctx).Create(&CustomerRow{ID: customer.ID, Name: customer.Name}).Error)
}

func (r *CustomerRepository) ListWithResources(ctx context.Context) ([]ports.CustomerWithResources, error) {
	var customers []CustomerRow
	if err := r.DB.WithContext(ctx).Order("id").Find(&customers).Error; err != nil {
		return nil, err
	}

	var quotas []ResourceQuotaRow
	if err := r.DB.WithContext(ctx).Order("customer_id, region_id, kind").Find(&quotas).Error; err != nil {
		return nil, err
	}

	byCustomer := map[string][]model.ResourceQuota{}
	for _, row := range quotas {
		byCustomer[row.CustomerID] = append(byCustomer[row.CustomerID], model.ResourceQuota{
			RegionID: row.RegionID,
			Kind:     model.ResourceKind(row.Kind),
			Limit:    row.LimitAmount,
		})
	}

	out := make([]ports.CustomerWithResources, len(customers))
	for i, row := range customers {
		resources := byCustomer[row.ID]
		if resources == nil {
			resources = []model.ResourceQuota{}
		}
		out[i] = ports.CustomerWithResources{
			Customer:  model.Customer{ID: row.ID, Name: row.Name},
			Resources: resources,
		}
	}
	return out, nil
}

func (r *CustomerRepository) Get(ctx context.Context, id string) (model.Customer, error) {
	var row CustomerRow
	if err := r.DB.WithContext(ctx).First(&row, "id = ?", id).Error; err != nil {
		return model.Customer{}, mapRead(err)
	}
	return model.Customer{ID: row.ID, Name: row.Name}, nil
}

func (r *CustomerRepository) Lock(ctx context.Context, tx *gorm.DB, id string) (model.Customer, error) {
	var row CustomerRow
	err := forUpdate(tx.WithContext(ctx)).First(&row, "id = ?", id).Error
	if err != nil {
		return model.Customer{}, mapRead(err)
	}
	return model.Customer{ID: row.ID, Name: row.Name}, nil
}

func (r *CustomerRepository) SaveContract(ctx context.Context, tx *gorm.DB, contract model.Contract) error {
	db := tx.WithContext(ctx)
	if err := db.Where("customer_id = ?", contract.CustomerID).Delete(&ResourceQuotaRow{}).Error; err != nil {
		return err
	}
	if err := db.Where("customer_id = ?", contract.CustomerID).Delete(&ProductQuotaRow{}).Error; err != nil {
		return err
	}

	if len(contract.ResourceQuotas) > 0 {
		rows := make([]ResourceQuotaRow, 0, len(contract.ResourceQuotas))
		for _, q := range contract.ResourceQuotas {
			rows = append(rows, ResourceQuotaRow{
				CustomerID: contract.CustomerID, RegionID: q.RegionID,
				Kind: string(q.Kind), LimitAmount: q.Limit,
			})
		}
		if err := mapWrite(db.Create(&rows).Error); err != nil {
			return err
		}
	}

	if len(contract.ProductQuotas) > 0 {
		rows := make([]ProductQuotaRow, 0, len(contract.ProductQuotas))
		for _, q := range contract.ProductQuotas {
			rows = append(rows, ProductQuotaRow{
				CustomerID: contract.CustomerID, ProductID: q.ProductID, LimitCount: q.Limit,
			})
		}
		if err := mapWrite(db.Create(&rows).Error); err != nil {
			return err
		}
	}
	return nil
}

func (r *CustomerRepository) Contract(ctx context.Context, customerID string) (model.Contract, error) {
	return loadContract(ctx, r.DB, customerID)
}

func (r *CustomerRepository) ResourceUsage(ctx context.Context, customerID, regionID string) (map[model.ResourceKind]int64, error) {
	rows := []struct {
		Kind   string
		Amount int64
	}{}
	err := r.DB.WithContext(ctx).Table("customer_resource_usage").
		Select("kind, amount").
		Where("customer_id = ? AND region_id = ?", customerID, regionID).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := map[model.ResourceKind]int64{}
	for _, row := range rows {
		out[model.ResourceKind(row.Kind)] = row.Amount
	}
	return out, nil
}

func (r *CustomerRepository) ProductUsage(ctx context.Context, customerID, productID string) (int, error) {
	var count int
	err := r.DB.WithContext(ctx).Table("customer_product_usage").
		Select("count").
		Where("customer_id = ? AND product_id = ?", customerID, productID).
		Scan(&count).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (r *CustomerRepository) AddResourceUsage(ctx context.Context, tx *gorm.DB, customerID, regionID string, lines []model.Line) error {
	if len(lines) == 0 {
		return nil
	}

	updated, err := updateCustomerResourceUsage(ctx, tx, customerID, regionID, lines)
	if err != nil {
		return err
	}

	missed, ok := unmatchedLine(lines, updated)
	if !ok {
		return nil
	}
	if missed.Amount < 0 {
		return model.ErrResourceUsageUnderflow.WithArgs(string(missed.Kind))
	}

	values, args := lineValues([]model.Line{missed})
	args = append(args, customerID, regionID)
	customerN := len(args) - 1
	regionN := len(args)
	q := fmt.Sprintf(`
		INSERT INTO customer_resource_usage (customer_id, region_id, kind, amount)
		SELECT $%d, $%d, v.kind, v.amount
		FROM (VALUES %s) AS v(kind, amount)
		WHERE v.amount > 0
		ON CONFLICT (customer_id, region_id, kind) DO NOTHING
		RETURNING kind
	`, customerN, regionN, values)
	var rows []struct {
		Kind string `gorm:"column:kind"`
	}
	if err := tx.WithContext(ctx).Raw(q, args...).Scan(&rows).Error; err != nil {
		return mapResourceUsageError(err, lines)
	}
	if len(rows) == 0 {
		return ports.ErrBusy
	}
	return nil
}

func updateCustomerResourceUsage(ctx context.Context, tx *gorm.DB, customerID, regionID string, lines []model.Line) ([]string, error) {
	values, args := lineValues(lines)
	args = append(args, customerID, regionID)
	customerN := len(args) - 1
	regionN := len(args)
	q := fmt.Sprintf(`
		UPDATE customer_resource_usage AS u
		SET amount = u.amount + v.amount
		FROM (VALUES %s) AS v(kind, amount)
		WHERE u.customer_id = $%d
		  AND u.region_id = $%d
		  AND u.kind = v.kind
		  AND u.amount + v.amount >= 0
		RETURNING u.kind
	`, values, customerN, regionN)

	var rows []struct {
		Kind string `gorm:"column:kind"`
	}
	if err := tx.WithContext(ctx).Raw(q, args...).Scan(&rows).Error; err != nil {
		return nil, mapResourceUsageError(err, lines)
	}
	updated := make([]string, len(rows))
	for i, row := range rows {
		updated[i] = row.Kind
	}
	return updated, nil
}

func mapResourceUsageError(err error, lines []model.Line) error {
	mapped := mapWrite(err)
	var et model.ErrorType
	if !errors.As(mapped, &et) || et.ErrorCode != model.ErrDatabaseConstraint.ErrorCode {
		return mapped
	}
	for _, line := range lines {
		if line.Amount < 0 {
			return model.ErrResourceUsageUnderflow.WithArgs(string(line.Kind))
		}
	}
	return mapped
}

func (r *CustomerRepository) AddProductUsage(ctx context.Context, tx *gorm.DB, customerID, productID string, delta int) error {
	if delta < 0 {
		res := tx.WithContext(ctx).Model(&CustomerProductUsageRow{}).
			Where("customer_id = ? AND product_id = ? AND count + ? >= 0", customerID, productID, delta).
			Update("count", gorm.Expr("count + ?", delta))
		if err := mapWrite(res.Error); err != nil {
			return err
		}
		if res.RowsAffected == 0 {
			return model.ErrProductUsageUnderflow.WithArgs(productID)
		}
		return nil
	}

	row := CustomerProductUsageRow{
		CustomerID: customerID, ProductID: productID, Count: delta,
	}
	res := tx.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "customer_id"}, {Name: "product_id"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"count": gorm.Expr("customer_product_usage.count + excluded.count"),
		}),
		Where: clause.Where{Exprs: []clause.Expression{
			gorm.Expr("customer_product_usage.count + excluded.count >= 0"),
		}},
	}).Create(&row)

	if err := mapWrite(res.Error); err != nil {
		var et model.ErrorType
		if delta < 0 && errors.As(err, &et) && et.ErrorCode == model.ErrDatabaseConstraint.ErrorCode {
			return model.ErrProductUsageUnderflow.WithArgs(productID)
		}
		return err
	}

	if res.RowsAffected == 0 && delta < 0 {
		return model.ErrProductUsageUnderflow.WithArgs(productID)
	}
	return nil
}

func (r *CustomerRepository) Capacity(ctx context.Context, tx *gorm.DB, customerID, regionID, productID string) (ports.CustomerCapacity, error) {
	out := ports.CustomerCapacity{
		Contract:     model.Contract{CustomerID: customerID},
		ResourceUsed: map[model.ResourceKind]int64{},
	}
	rows := []struct {
		Kind  string
		Limit int64 `gorm:"column:limit_amount"`
		Used  int64
	}{}
	err := tx.WithContext(ctx).Table("resource_quotas q").
		Select("q.kind, q.limit_amount, COALESCE(u.amount, 0) as used").
		Joins("LEFT JOIN customer_resource_usage u ON u.customer_id = q.customer_id AND u.region_id = q.region_id AND u.kind = q.kind").
		Where("q.customer_id = ? AND q.region_id = ?", customerID, regionID).
		Scan(&rows).Error
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		kind := model.ResourceKind(row.Kind)
		out.Contract.ResourceQuotas = append(out.Contract.ResourceQuotas, model.ResourceQuota{
			RegionID: regionID, Kind: kind, Limit: row.Limit,
		})
		out.ResourceUsed[kind] = row.Used
	}

	var quotas []struct {
		Limit int `gorm:"column:limit_count"`
		Used  int
	}
	err = tx.WithContext(ctx).Table("product_quotas q").
		Select("q.limit_count, COALESCE(u.count, 0) as used").
		Joins("LEFT JOIN customer_product_usage u ON u.customer_id = q.customer_id AND u.product_id = q.product_id").
		Where("q.customer_id = ? AND q.product_id = ?", customerID, productID).
		Scan(&quotas).Error
	if err != nil {
		return out, err
	}
	if len(quotas) == 1 {
		out.Contract.ProductQuotas = append(out.Contract.ProductQuotas, model.ProductQuota{
			ProductID: productID, Limit: quotas[0].Limit,
		})
		out.ProductUsed = quotas[0].Used
	}
	return out, nil
}

func loadContract(ctx context.Context, tx *gorm.DB, customerID string) (model.Contract, error) {
	contract := model.Contract{CustomerID: customerID}
	var rq []struct {
		RegionID string
		Kind     string
		Limit    int64 `gorm:"column:limit_amount"`
	}
	if err := tx.WithContext(ctx).Table("resource_quotas").
		Where("customer_id = ?", customerID).
		Find(&rq).Error; err != nil {
		return contract, err
	}
	for _, q := range rq {
		contract.ResourceQuotas = append(contract.ResourceQuotas, model.ResourceQuota{
			RegionID: q.RegionID, Kind: model.ResourceKind(q.Kind), Limit: q.Limit,
		})
	}
	var pq []struct {
		ProductID string
		Limit     int `gorm:"column:limit_count"`
	}
	if err := tx.WithContext(ctx).Table("product_quotas").
		Where("customer_id = ?", customerID).
		Find(&pq).Error; err != nil {
		return contract, err
	}
	for _, q := range pq {
		contract.ProductQuotas = append(contract.ProductQuotas, model.ProductQuota{
			ProductID: q.ProductID, Limit: q.Limit,
		})
	}
	return contract, nil
}
