package postgres

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type RepositoryBase struct {
	DB *gorm.DB
}

func NewRepositoryBase(db *gorm.DB) RepositoryBase {
	return RepositoryBase{DB: db}
}

func (r *RepositoryBase) BeginTx(ctx context.Context) (*gorm.DB, error) {
	tx := r.DB.WithContext(ctx).Begin()
	if tx.Error != nil {
		return nil, tx.Error
	}
	return tx, nil
}

func (r *RepositoryBase) CommitTx(tx *gorm.DB) error {
	return mapTxError(tx.Commit().Error)
}

func forUpdate(db *gorm.DB) *gorm.DB {
	return db.Clauses(clause.Locking{Strength: "UPDATE"})
}
