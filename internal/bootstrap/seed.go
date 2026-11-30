package bootstrap

import (
	"context"

	"github.com/javidrasouli/cloud-capacity-api/internal/capacity"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
	"github.com/javidrasouli/cloud-capacity-api/pkg/seed"
)

// Seeder writes a catalog once, when the database has no regions yet.
type Seeder struct {
	regions   ports.RegionRepository
	pools     ports.PoolRepository
	products  ports.ProductRepository
	customers ports.CustomerRepository
}

func NewSeeder(
	regions ports.RegionRepository,
	pools ports.PoolRepository,
	products ports.ProductRepository,
	customers ports.CustomerRepository,
) *Seeder {
	return &Seeder{
		regions:   regions,
		pools:     pools,
		products:  products,
		customers: customers,
	}
}

func (s *Seeder) Run(ctx context.Context, cat seed.Catalog) error {
	tx, err := s.regions.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := s.regions.LockBootstrap(ctx, tx); err != nil {
		return err
	}
	regions, err := s.regions.List(ctx)
	if err != nil {
		return err
	}
	if len(regions) > 0 {
		return nil
	}
	for _, region := range cat.Regions {
		if err := s.regions.InsertWithTx(ctx, tx, region); err != nil {
			return err
		}
	}
	for _, pool := range cat.Pools {
		if err := s.pools.InsertWithTx(ctx, tx, pool); err != nil {
			return err
		}
	}
	for _, product := range cat.Products {
		if err := (capacity.Policy{}).MatchProductPools(cat.Pools, product); err != nil {
			return err
		}
		if err := s.products.InsertWithTx(ctx, tx, product); err != nil {
			return err
		}
	}
	for _, customer := range cat.Customers {
		if err := s.customers.InsertWithTx(ctx, tx, customer); err != nil {
			return err
		}
	}
	for _, contract := range cat.Contracts {
		if err := s.customers.SaveContract(ctx, tx, contract); err != nil {
			return err
		}
	}
	return s.regions.CommitTx(tx)
}
