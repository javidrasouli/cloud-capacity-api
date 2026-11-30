package postgres

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

type PoolRepository struct {
	RepositoryBase
}

func NewPoolRepository(db *gorm.DB) *PoolRepository {
	return &PoolRepository{RepositoryBase: NewRepositoryBase(db)}
}

func (r *PoolRepository) Insert(ctx context.Context, pool model.Pool) error {
	return insertPool(ctx, r.DB, pool)
}

func (r *PoolRepository) InsertWithTx(ctx context.Context, tx *gorm.DB, pool model.Pool) error {
	return insertPool(ctx, tx, pool)
}

func insertPool(ctx context.Context, db *gorm.DB, pool model.Pool) error {
	row := ResourcePoolRow{
		RegionID: pool.RegionID, Kind: string(pool.Kind), Mode: string(pool.Mode),
		Quantum: pool.Quantum, Total: pool.Total, Reserved: pool.Reserved,
		Allocated: pool.Allocated, Version: pool.Version,
	}
	return mapWrite(db.WithContext(ctx).Create(&row).Error)
}

func (r *PoolRepository) Get(ctx context.Context, regionID string, kind model.ResourceKind) (model.Pool, error) {
	return poolGet(ctx, r.DB, regionID, kind)
}

func poolGet(ctx context.Context, db *gorm.DB, regionID string, kind model.ResourceKind) (model.Pool, error) {
	var row ResourcePoolRow
	err := db.WithContext(ctx).Where("region_id = ? AND kind = ?", regionID, string(kind)).First(&row).Error
	if err != nil {
		return model.Pool{}, mapRead(err)
	}
	return poolFromRow(row), nil
}

func (r *PoolRepository) List(ctx context.Context, regionID string) ([]model.Pool, error) {
	q := r.DB.WithContext(ctx).Order("region_id, kind")
	if regionID != "" {
		q = q.Where("region_id = ?", regionID)
	}
	var rows []ResourcePoolRow
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]model.Pool, len(rows))
	for i, row := range rows {
		out[i] = poolFromRow(row)
	}
	return out, nil
}

func (r *PoolRepository) Lock(ctx context.Context, tx *gorm.DB, regionID string, kinds []model.ResourceKind) (map[model.ResourceKind]model.Pool, error) {
	names := make([]string, len(kinds))
	for i, k := range kinds {
		names[i] = string(k)
	}
	var rows []ResourcePoolRow
	err := forUpdate(tx.WithContext(ctx)).
		Where("region_id = ? AND kind IN ?", regionID, names).
		Order("kind").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) != len(kinds) {
		sort.Slice(kinds, func(i, j int) bool { return kinds[i] < kinds[j] })
		found := map[model.ResourceKind]struct{}{}
		for _, row := range rows {
			found[model.ResourceKind(row.Kind)] = struct{}{}
		}
		for _, k := range kinds {
			if _, ok := found[k]; !ok {
				return nil, model.ErrPoolNotConfigured.WithArgs(string(k), regionID)
			}
		}
	}
	out := make(map[model.ResourceKind]model.Pool, len(rows))
	for _, row := range rows {
		out[model.ResourceKind(row.Kind)] = poolFromRow(row)
	}
	return out, nil
}

func (r *PoolRepository) LockOne(ctx context.Context, tx *gorm.DB, regionID string, kind model.ResourceKind) (model.Pool, error) {
	var row ResourcePoolRow
	err := forUpdate(tx.WithContext(ctx)).
		Where("region_id = ? AND kind = ?", regionID, string(kind)).
		First(&row).Error
	if err != nil {
		return model.Pool{}, mapRead(err)
	}
	return poolFromRow(row), nil
}

func (r *PoolRepository) Save(ctx context.Context, tx *gorm.DB, pool model.Pool) error {
	res := tx.WithContext(ctx).Model(&ResourcePoolRow{}).
		Where("region_id = ? AND kind = ? AND version = ?", pool.RegionID, string(pool.Kind), pool.Version-1).
		Updates(map[string]interface{}{
			"total":   pool.Total,
			"version": pool.Version,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 1 {
		return nil
	}
	current, err := poolGet(ctx, tx, pool.RegionID, pool.Kind)
	if err != nil {
		return err
	}
	if current.Reserved+current.Allocated > pool.Total {
		return model.ErrPoolTotalBelowUsage.WithArgs(pool.RegionID, string(pool.Kind))
	}
	return ports.ErrBusy
}

func (r *PoolRepository) AddReserved(ctx context.Context, tx *gorm.DB, regionID string, lines []model.Line) error {
	updated, err := updatePools(ctx, tx, regionID, lines,
		"reserved = p.reserved + v.amount, version = p.version + 1",
		"p.reserved + v.amount >= 0 AND p.total - p.allocated - (p.reserved + v.amount) >= 0",
	)
	if err != nil {
		return err
	}

	missed, ok := unmatchedLine(lines, updated)
	if !ok {
		return nil
	}

	current, err := poolGet(ctx, tx, regionID, missed.Kind)
	if err != nil {
		return err
	}
	if missed.Amount > 0 {
		return model.ErrInsufficientCapacity.WithArgs(string(missed.Kind), regionID, current.Available(), missed.Amount)
	}
	return model.ErrPoolCounterRefused.WithArgs(string(missed.Kind), regionID)
}

func (r *PoolRepository) AddAllocated(ctx context.Context, tx *gorm.DB, regionID string, lines []model.Line) error {
	updated, err := updatePools(ctx, tx, regionID, lines,
		"allocated = p.allocated + v.amount, version = p.version + 1",
		"p.allocated + v.amount >= 0 AND p.total - p.reserved - (p.allocated + v.amount) >= 0",
	)
	if err != nil {
		return err
	}

	missed, ok := unmatchedLine(lines, updated)
	if !ok {
		return nil
	}

	if _, err := poolGet(ctx, tx, regionID, missed.Kind); err != nil {
		return err
	}
	return model.ErrPoolCounterRefused.WithArgs(string(missed.Kind), regionID)
}

func (r *PoolRepository) MoveReservedToAllocated(ctx context.Context, tx *gorm.DB, regionID string, lines []model.Line) error {
	for _, line := range lines {
		if line.Amount <= 0 {
			return model.ErrCapacityTransferInvalid
		}
	}

	updated, err := updatePools(ctx, tx, regionID, lines,
		"reserved = p.reserved - v.amount, allocated = p.allocated + v.amount, version = p.version + 1",
		"p.reserved >= v.amount",
	)
	if err != nil {
		return err
	}

	missed, ok := unmatchedLine(lines, updated)
	if !ok {
		return nil
	}
	return model.ErrReservedCapacityMissing.WithArgs(string(missed.Kind), regionID)
}

func updatePools(ctx context.Context, tx *gorm.DB, regionID string, lines []model.Line, setClause, whereClause string) ([]string, error) {
	if len(lines) == 0 {
		return nil, nil
	}

	values, args := lineValues(lines)
	args = append(args, regionID)
	q := fmt.Sprintf(`
		UPDATE resource_pools AS p
		SET %s
		FROM (VALUES %s) AS v(kind, amount)
		WHERE p.region_id = $%d
		  AND p.kind = v.kind
		  AND %s
		RETURNING p.kind
	`, setClause, values, len(args), whereClause)

	var rows []struct {
		Kind string `gorm:"column:kind"`
	}
	if err := tx.WithContext(ctx).Raw(q, args...).Scan(&rows).Error; err != nil {
		return nil, mapWrite(err)
	}

	updated := make([]string, len(rows))
	for i, row := range rows {
		updated[i] = row.Kind
	}
	return updated, nil
}

func lineValues(lines []model.Line) (string, []any) {
	var b strings.Builder
	args := make([]any, 0, len(lines)*2)
	for i, line := range lines {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "($%d::text, $%d::bigint)", len(args)+1, len(args)+2)
		args = append(args, string(line.Kind), line.Amount)
	}
	return b.String(), args
}

func unmatchedLine(lines []model.Line, updated []string) (model.Line, bool) {
	found := map[string]struct{}{}
	for _, kind := range updated {
		found[kind] = struct{}{}
	}
	for _, line := range lines {
		if _, ok := found[string(line.Kind)]; !ok {
			return line, true
		}
	}
	return model.Line{}, false
}
