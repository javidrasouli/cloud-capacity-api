package postgres

import (
	"context"

	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
)

type RegionRepository struct {
	RepositoryBase
}

func NewRegionRepository(db *gorm.DB) *RegionRepository {
	return &RegionRepository{RepositoryBase: NewRepositoryBase(db)}
}

func (r *RegionRepository) LockBootstrap(ctx context.Context, tx *gorm.DB) error {
	return tx.WithContext(ctx).Exec(`SELECT pg_advisory_xact_lock(?)`, int64(0x434341434154)).Error
}

func (r *RegionRepository) Insert(ctx context.Context, region model.Region) error {
	return insertRegion(ctx, r.DB, region)
}

func (r *RegionRepository) InsertWithTx(ctx context.Context, tx *gorm.DB, region model.Region) error {
	return insertRegion(ctx, tx, region)
}

func insertRegion(ctx context.Context, db *gorm.DB, region model.Region) error {
	return mapWrite(db.WithContext(ctx).Create(&RegionRow{ID: region.ID, Name: region.Name}).Error)
}

func (r *RegionRepository) Get(ctx context.Context, id string) (model.Region, error) {
	return regionGet(ctx, r.DB, id)
}

func (r *RegionRepository) ListIDs(ctx context.Context, tx *gorm.DB, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	var found []string
	err := tx.WithContext(ctx).Model(&RegionRow{}).Where("id IN ?", ids).Pluck("id", &found).Error
	return found, err
}

func regionGet(ctx context.Context, db *gorm.DB, id string) (model.Region, error) {
	var row RegionRow
	if err := db.WithContext(ctx).First(&row, "id = ?", id).Error; err != nil {
		return model.Region{}, mapRead(err)
	}
	return model.Region{ID: row.ID, Name: row.Name}, nil
}

func (r *RegionRepository) List(ctx context.Context) ([]model.Region, error) {
	var rows []RegionRow
	if err := r.DB.WithContext(ctx).Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]model.Region, len(rows))
	for i, row := range rows {
		out[i] = model.Region{ID: row.ID, Name: row.Name}
	}
	return out, nil
}
