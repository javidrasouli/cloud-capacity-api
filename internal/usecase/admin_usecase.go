package usecase

import (
	"context"

	"gorm.io/gorm"

	"github.com/javidrasouli/cloud-capacity-api/internal/capacity"
	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

type AdminUseCase struct {
	regionsRepo   ports.RegionRepository
	poolsRepo     ports.PoolRepository
	productsRepo  ports.ProductRepository
	customersRepo ports.CustomerRepository
	queries       ports.CustomerQueries
	sweeper       ports.Sweeper
	allocations   *AllocationUseCase
}

func NewAdminUseCase(
	regions ports.RegionRepository,
	pools ports.PoolRepository,
	products ports.ProductRepository,
	customers ports.CustomerRepository,
	queries ports.CustomerQueries,
	sweeper ports.Sweeper,
	allocations *AllocationUseCase,
) *AdminUseCase {
	return &AdminUseCase{
		regionsRepo:   regions,
		poolsRepo:     pools,
		productsRepo:  products,
		customersRepo: customers,
		queries:       queries,
		sweeper:       sweeper,
		allocations:   allocations,
	}
}

func (uc *AdminUseCase) Release(ctx context.Context, in ports.LifecycleInput) (ports.Result, error) {
	ctx, span := tracer.Start(ctx, "admin.release")
	defer span.End()

	return uc.allocations.releaseForAdmin(ctx, in)
}

func (uc *AdminUseCase) Sweep(ctx context.Context, limit int) (int, error) {
	ctx, span := tracer.Start(ctx, "admin.sweep")
	defer span.End()

	n, err := uc.sweeper.Sweep(ctx, limit)
	if err != nil {
		return n, repoError(err, "sweep expired holds")
	}

	return n, nil
}

func (uc *AdminUseCase) CreateRegion(ctx context.Context, region model.Region) (model.Region, error) {
	ctx, span := tracer.Start(ctx, "admin.createRegion")
	defer span.End()

	if err := uc.regionsRepo.Insert(ctx, region); err != nil {
		return model.Region{}, repoError(err, "insert region")
	}

	return region, nil
}

func (uc *AdminUseCase) ListRegions(ctx context.Context) ([]model.Region, error) {
	ctx, span := tracer.Start(ctx, "admin.listRegions")
	defer span.End()

	regions, err := uc.regionsRepo.List(ctx)
	if err != nil {
		return nil, repoError(err, "list regions")
	}

	return regions, nil
}

func (uc *AdminUseCase) CreatePool(ctx context.Context, pool model.Pool) (model.Pool, error) {
	ctx, span := tracer.Start(ctx, "admin.createPool")
	defer span.End()

	if _, err := uc.regionsRepo.Get(ctx, pool.RegionID); err != nil {
		return model.Pool{}, repoError(notFound(err, model.ErrRegionNotFound), "get region for pool")
	}

	if err := uc.poolsRepo.Insert(ctx, pool); err != nil {
		return model.Pool{}, repoError(err, "insert pool")
	}

	return pool, nil
}

func (uc *AdminUseCase) ListPools(ctx context.Context, regionID string) ([]model.Pool, error) {
	ctx, span := tracer.Start(ctx, "admin.listPools")
	defer span.End()

	pools, err := uc.poolsRepo.List(ctx, regionID)
	if err != nil {
		return nil, repoError(err, "list pools")
	}

	return pools, nil
}

func (uc *AdminUseCase) UpdatePoolTotal(ctx context.Context, regionID string, kind model.ResourceKind, total int64) (model.Pool, error) {
	ctx, span := tracer.Start(ctx, "admin.updatePool")
	defer span.End()

	tx, err := uc.poolsRepo.BeginTx(ctx)
	if err != nil {
		return model.Pool{}, repoError(err, "begin update pool")
	}
	defer tx.Rollback()

	pool, err := uc.poolsRepo.LockOne(ctx, tx, regionID, kind)
	if err != nil {
		return model.Pool{}, repoError(notFound(err, model.ErrPoolNotFound), "lock pool")
	}

	next, derr := pool.WithTotal(total)
	if derr != nil {
		return model.Pool{}, derr
	}

	if err := uc.poolsRepo.Save(ctx, tx, next); err != nil {
		return model.Pool{}, repoError(err, "save pool")
	}

	if err := uc.poolsRepo.CommitTx(tx); err != nil {
		return model.Pool{}, repoError(err, "commit update pool")
	}

	return next, nil
}

func (uc *AdminUseCase) CreateProduct(ctx context.Context, product model.Product) (model.Product, error) {
	ctx, span := tracer.Start(ctx, "admin.createProduct")
	defer span.End()

	if _, err := uc.regionsRepo.Get(ctx, product.RegionID); err != nil {
		return model.Product{}, repoError(notFound(err, model.ErrRegionNotFound), "get region for product")
	}

	pools, err := uc.poolsRepo.List(ctx, product.RegionID)
	if err != nil {
		return model.Product{}, repoError(err, "list pools for product")
	}

	if err := (capacity.Policy{}).MatchProductPools(pools, product); err != nil {
		return model.Product{}, err
	}

	if err := uc.productsRepo.Insert(ctx, product); err != nil {
		return model.Product{}, repoError(err, "insert product")
	}

	return product, nil
}

func (uc *AdminUseCase) UpdateProduct(ctx context.Context, id string, upd ports.ProductUpdate) (model.Product, error) {
	ctx, span := tracer.Start(ctx, "admin.updateProduct")
	defer span.End()

	tx, err := uc.productsRepo.BeginTx(ctx)
	if err != nil {
		return model.Product{}, repoError(err, "begin update product")
	}
	defer tx.Rollback()

	_, err = uc.productsRepo.LockSales(ctx, tx, id)
	if err != nil {
		return model.Product{}, repoError(notFound(err, model.ErrProductNotFound), "lock product sales")
	}

	cur, err := uc.productsRepo.GetWithTx(ctx, tx, id)
	if err != nil {
		return model.Product{}, repoError(notFound(err, model.ErrProductNotFound), "get product")
	}

	if upd.Active != nil {
		cur.Active = *upd.Active
	}

	if upd.HoldTTL != nil {
		cur.HoldTTL = *upd.HoldTTL
	}

	if upd.SalesLimitSet {
		cur.SalesLimit = upd.SalesLimit
	}

	if err := uc.productsRepo.SavePolicy(ctx, tx, cur); err != nil {
		return model.Product{}, repoError(err, "save product policy")
	}

	if err := uc.productsRepo.CommitTx(tx); err != nil {
		return model.Product{}, repoError(err, "commit update product")
	}

	return cur, nil
}

func (uc *AdminUseCase) ListProducts(ctx context.Context, regionID string) ([]model.Product, error) {
	ctx, span := tracer.Start(ctx, "admin.listProducts")
	defer span.End()

	products, err := uc.productsRepo.List(ctx, regionID)
	if err != nil {
		return nil, repoError(err, "list products")
	}

	return products, nil
}

func (uc *AdminUseCase) ListCustomers(ctx context.Context) ([]ports.CustomerWithResources, error) {
	ctx, span := tracer.Start(ctx, "admin.listCustomers")
	defer span.End()

	customers, err := uc.customersRepo.ListWithResources(ctx)
	if err != nil {
		return nil, repoError(err, "list customers")
	}

	return customers, nil
}

func (uc *AdminUseCase) CreateCustomer(ctx context.Context, customer model.Customer) (model.Customer, error) {
	ctx, span := tracer.Start(ctx, "admin.createCustomer")
	defer span.End()

	if err := uc.customersRepo.Insert(ctx, customer); err != nil {
		return model.Customer{}, repoError(err, "insert customer")
	}

	return customer, nil
}

func (uc *AdminUseCase) PutContract(ctx context.Context, contract model.Contract) (model.Contract, error) {
	ctx, span := tracer.Start(ctx, "admin.putContract")
	defer span.End()

	tx, err := uc.customersRepo.BeginTx(ctx)
	if err != nil {
		return model.Contract{}, repoError(err, "begin put contract")
	}
	defer tx.Rollback()

	if _, err := uc.customersRepo.Lock(ctx, tx, contract.CustomerID); err != nil {
		return model.Contract{}, repoError(notFound(err, model.ErrCustomerNotFound), "lock customer for contract")
	}

	if err := uc.regionsExist(ctx, tx, contract.ResourceQuotas); err != nil {
		return model.Contract{}, err
	}

	if err := uc.productsExist(ctx, tx, contract.ProductQuotas); err != nil {
		return model.Contract{}, err
	}

	if err := uc.customersRepo.SaveContract(ctx, tx, contract); err != nil {
		return model.Contract{}, repoError(err, "save contract")
	}

	if err := uc.customersRepo.CommitTx(tx); err != nil {
		return model.Contract{}, repoError(err, "commit put contract")
	}

	return contract, nil
}

func (uc *AdminUseCase) GetCustomer(ctx context.Context, id string) (model.Customer, model.Contract, error) {
	ctx, span := tracer.Start(ctx, "admin.getCustomer")
	defer span.End()

	customer, contract, err := uc.queries.ReadCustomerSnapshot(ctx, id)
	if err == nil {
		return customer, contract, nil
	}

	return customer, contract, repoError(notFound(err, model.ErrCustomerNotFound), "read customer")
}

func (uc *AdminUseCase) regionsExist(ctx context.Context, tx *gorm.DB, quotas []model.ResourceQuota) error {
	if len(quotas) == 0 {
		return nil
	}

	ids := make([]string, len(quotas))
	for i, quota := range quotas {
		ids[i] = quota.RegionID
	}

	found, err := uc.regionsRepo.ListIDs(ctx, tx, ids)
	if err != nil {
		return repoError(err, "list regions for contract")
	}

	present := map[string]struct{}{}
	for _, id := range found {
		present[id] = struct{}{}
	}
	for _, id := range ids {
		if _, ok := present[id]; !ok {
			return model.ErrRegionNotFound
		}
	}

	return nil
}

func (uc *AdminUseCase) productsExist(ctx context.Context, tx *gorm.DB, quotas []model.ProductQuota) error {
	if len(quotas) == 0 {
		return nil
	}

	ids := make([]string, len(quotas))
	for i, quota := range quotas {
		ids[i] = quota.ProductID
	}

	found, err := uc.productsRepo.ListIDs(ctx, tx, ids)
	if err != nil {
		return repoError(err, "list products for contract")
	}

	present := map[string]struct{}{}
	for _, id := range found {
		present[id] = struct{}{}
	}
	for _, id := range ids {
		if _, ok := present[id]; !ok {
			return model.ErrProductNotFound
		}
	}

	return nil
}
