package postgres

import (
	"context"

	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

func readCapacitySnapshot(ctx context.Context, tx *gorm.DB, f ports.CapacityFilter) (ports.CapacitySnapshot, error) {
	out := ports.CapacitySnapshot{
		Contract:      model.Contract{CustomerID: f.CustomerID},
		Pools:         map[string]map[model.ResourceKind]model.Pool{},
		ResourceUsage: map[string]map[model.ResourceKind]int64{},
	}

	if f.CustomerID != "" {
		var row CustomerRow
		err := tx.WithContext(ctx).Select("id").First(&row, "id = ?", f.CustomerID).Error
		if err != nil {
			return out, mapRead(err)
		}
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 51
	}

	q := tx.WithContext(ctx).Table("products p").
		Select(`p.id, p.code, p.name, p.region_id, p.requirements, p.sales_limit, p.hold_ttl_ns, p.active,
			COALESCE(s.count, 0) as sales_count, q.limit_count, COALESCE(u.count, 0) as product_used`).
		Joins("LEFT JOIN product_sales s ON s.product_id = p.id").
		Joins("LEFT JOIN product_quotas q ON q.product_id = p.id AND q.customer_id = ?", f.CustomerID).
		Joins("LEFT JOIN customer_product_usage u ON u.product_id = p.id AND u.customer_id = ?", f.CustomerID)

	if f.RegionID != "" {
		q = q.Where("p.region_id = ?", f.RegionID)
	}

	if f.ProductID != "" {
		q = q.Where("p.id = ?", f.ProductID)
	}

	if f.After.ProductID != "" {
		q = q.Where("(p.region_id, p.code, p.id) > (?, ?, ?)", f.After.RegionID, f.After.Code, f.After.ProductID)
	}

	q = q.Order("p.region_id, p.code, p.id").Limit(limit)
	type prodRow struct {
		ProductRow
		SalesCount  int  `gorm:"column:sales_count"`
		LimitCount  *int `gorm:"column:limit_count"`
		ProductUsed int  `gorm:"column:product_used"`
	}

	var products []prodRow
	if err := q.Scan(&products).Error; err != nil {
		return out, err
	}

	regions := map[string]bool{}
	for _, row := range products {
		product, err := productFromRow(row.ProductRow)
		if err != nil {
			return out, err
		}
		out.Products = append(out.Products, ports.CapacityProduct{
			Product: product, SalesUsed: row.SalesCount, ProductUsed: row.ProductUsed,
		})
		regions[product.RegionID] = true
		if row.LimitCount != nil {
			out.Contract.ProductQuotas = append(out.Contract.ProductQuotas, model.ProductQuota{
				ProductID: product.ID, Limit: *row.LimitCount,
			})
		}
	}

	if len(regions) == 0 {
		return out, nil
	}

	regionIDs := make([]string, 0, len(regions))
	for id := range regions {
		regionIDs = append(regionIDs, id)
	}

	var poolRows []ResourcePoolRow
	if err := tx.WithContext(ctx).Where("region_id IN ?", regionIDs).Order("region_id, kind").Find(&poolRows).Error; err != nil {
		return out, err
	}

	for _, row := range poolRows {
		if out.Pools[row.RegionID] == nil {
			out.Pools[row.RegionID] = map[model.ResourceKind]model.Pool{}
		}
		out.Pools[row.RegionID][model.ResourceKind(row.Kind)] = poolFromRow(row)
	}

	if f.CustomerID == "" {
		return out, nil
	}

	type quotaRow struct {
		RegionID string
		Kind     string
		Limit    int64 `gorm:"column:limit_amount"`
		Used     int64
	}

	var quotas []quotaRow
	err := tx.WithContext(ctx).Table("resource_quotas q").
		Select("q.region_id, q.kind, q.limit_amount, COALESCE(u.amount, 0) as used").
		Joins("LEFT JOIN customer_resource_usage u ON u.customer_id = q.customer_id AND u.region_id = q.region_id AND u.kind = q.kind").
		Where("q.customer_id = ? AND q.region_id IN ?", f.CustomerID, regionIDs).
		Order("q.region_id, q.kind").
		Scan(&quotas).Error
	if err != nil {
		return out, err
	}

	for _, qrow := range quotas {
		kind := model.ResourceKind(qrow.Kind)
		out.Contract.ResourceQuotas = append(out.Contract.ResourceQuotas, model.ResourceQuota{
			RegionID: qrow.RegionID, Kind: kind, Limit: qrow.Limit,
		})
		if out.ResourceUsage[qrow.RegionID] == nil {
			out.ResourceUsage[qrow.RegionID] = map[model.ResourceKind]int64{}
		}
		out.ResourceUsage[qrow.RegionID][kind] = qrow.Used
	}

	return out, nil
}
