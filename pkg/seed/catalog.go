package seed

import (
	"time"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
)

type Catalog struct {
	Regions   []model.Region
	Pools     []model.Pool
	Products  []model.Product
	Customers []model.Customer
	Contracts []model.Contract
}

func Demo() Catalog {
	must := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	region := func(id, name string) model.Region {
		r, err := model.NewRegion(id, name)
		must(err)
		return r
	}
	pool := func(regionID string, kind model.ResourceKind, total int64) model.Pool {
		p, err := model.NewPool(regionID, kind, kind.DefaultMode(), 1, total)
		must(err)
		return p
	}
	product := func(id, code, name, regionID string, reqs []model.Requirement, sales *int, ttl time.Duration) model.Product {
		p, err := model.NewProduct(id, code, name, regionID, reqs, sales, ttl, true)
		must(err)
		return p
	}
	customer := func(id, name string) model.Customer {
		c, err := model.NewCustomer(id, name)
		must(err)
		return c
	}
	contract := func(id string, resources []model.ResourceQuota, products []model.ProductQuota) model.Contract {
		c, err := model.NewContract(id, resources, products)
		must(err)
		return c
	}

	vmSmall := []model.Requirement{
		{Kind: model.KindCPU, Amount: 1000},
		{Kind: model.KindRAM, Amount: 2048},
		{Kind: model.KindStorage, Amount: 25},
		{Kind: model.KindPublicIP, Amount: 1},
	}
	vmLarge := []model.Requirement{
		{Kind: model.KindCPU, Amount: 4000},
		{Kind: model.KindRAM, Amount: 8192},
		{Kind: model.KindStorage, Amount: 80},
		{Kind: model.KindPublicIP, Amount: 1},
	}
	vmGPU := []model.Requirement{
		{Kind: model.KindCPU, Amount: 8000},
		{Kind: model.KindRAM, Amount: 32768},
		{Kind: model.KindStorage, Amount: 100},
		{Kind: model.KindGPU, Amount: 1},
		{Kind: model.KindPublicIP, Amount: 1},
	}
	salesGPU := 4

	return Catalog{
		Regions: []model.Region{
			region("thr-1", "Tehran 1"),
			region("tbz-1", "Tabriz 1"),
		},
		Pools: []model.Pool{
			pool("thr-1", model.KindCPU, 128000),
			pool("thr-1", model.KindRAM, 524288),
			pool("thr-1", model.KindStorage, 20000),
			pool("thr-1", model.KindGPU, 8),
			pool("thr-1", model.KindPublicIP, 32),
			pool("thr-1", model.KindManagedPostgres, 10),
			pool("tbz-1", model.KindCPU, 64000),
			pool("tbz-1", model.KindRAM, 262144),
			pool("tbz-1", model.KindStorage, 10000),
			pool("tbz-1", model.KindPublicIP, 16),
		},
		Products: []model.Product{
			product("vm.small.thr", "vm.small", "Small virtual machine", "thr-1", vmSmall, nil, 15*time.Minute),
			product("vm.large.thr", "vm.large", "Large virtual machine", "thr-1", vmLarge, nil, 15*time.Minute),
			product("vm.gpu.thr", "vm.gpu", "GPU virtual machine", "thr-1", vmGPU, &salesGPU, 2*time.Minute),
			product("dbaas.pg.thr", "dbaas.pg.small", "Managed Postgres", "thr-1", []model.Requirement{{Kind: model.KindManagedPostgres, Amount: 1}}, nil, 10*time.Minute),
			product("volume.ssd.thr", "volume.ssd", "SSD volume", "thr-1", []model.Requirement{{Kind: model.KindStorage, Amount: 1}}, nil, 15*time.Minute),
			product("vm.small.tbz", "vm.small", "Small virtual machine", "tbz-1", vmSmall, nil, 15*time.Minute),
		},
		Customers: []model.Customer{
			customer("cust-acme", "Acme Cloud"),
			customer("cust-nova", "Nova Labs"),
		},
		Contracts: []model.Contract{
			contract("cust-acme", []model.ResourceQuota{
				{RegionID: "thr-1", Kind: model.KindCPU, Limit: 64000},
				{RegionID: "thr-1", Kind: model.KindRAM, Limit: 262144},
				{RegionID: "thr-1", Kind: model.KindStorage, Limit: 10000},
				{RegionID: "thr-1", Kind: model.KindGPU, Limit: 8},
				{RegionID: "thr-1", Kind: model.KindPublicIP, Limit: 16},
				{RegionID: "thr-1", Kind: model.KindManagedPostgres, Limit: 5},
				{RegionID: "tbz-1", Kind: model.KindCPU, Limit: 16000},
				{RegionID: "tbz-1", Kind: model.KindRAM, Limit: 65536},
				{RegionID: "tbz-1", Kind: model.KindStorage, Limit: 2000},
				{RegionID: "tbz-1", Kind: model.KindPublicIP, Limit: 8},
			}, []model.ProductQuota{
				{ProductID: "vm.small.thr", Limit: 50},
				{ProductID: "vm.large.thr", Limit: 20},
				{ProductID: "vm.gpu.thr", Limit: 20},
				{ProductID: "dbaas.pg.thr", Limit: 5},
				{ProductID: "volume.ssd.thr", Limit: 100},
				{ProductID: "vm.small.tbz", Limit: 20},
			}),
			contract("cust-nova", []model.ResourceQuota{
				{RegionID: "thr-1", Kind: model.KindCPU, Limit: 16000},
				{RegionID: "thr-1", Kind: model.KindRAM, Limit: 65536},
				{RegionID: "thr-1", Kind: model.KindStorage, Limit: 1000},
				{RegionID: "thr-1", Kind: model.KindGPU, Limit: 1},
				{RegionID: "thr-1", Kind: model.KindPublicIP, Limit: 2},
			}, []model.ProductQuota{
				{ProductID: "vm.small.thr", Limit: 5},
				{ProductID: "vm.gpu.thr", Limit: 2},
				{ProductID: "volume.ssd.thr", Limit: 20},
			}),
		},
	}
}
