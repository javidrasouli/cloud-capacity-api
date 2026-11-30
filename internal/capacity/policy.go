// Package capacity contains domain policies that evaluate rules spanning a
// product, resource pools, a customer contract and current usage.
package capacity

import (
	"sort"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
)

// Policy evaluates capacity rules that span products, pools, contracts and
// current usage. It is stateless and safe to reuse.
type Policy struct{}

// Usage is consumption that already counts against a contract (held plus
// committed) and the product's global held-plus-committed sales count.
type Usage struct {
	ResourceUsed map[model.ResourceKind]int64
	ProductUsed  int
	SalesUsed    int
}

// Offer is the capacity view for one customer and one product.
// Sellable is how many additional instances would be accepted at this instant.
// It uses the same ceilings as reservation, so the number is not a raw pool
// size the customer is not allowed to buy.
type Offer struct {
	Sellable       int
	LimitingFactor string
	Resources      []ResourceOffer
}

// ResourceOffer is one line of a capacity view.
type ResourceOffer struct {
	Kind               model.ResourceKind
	Mode               model.SupplyMode
	Unit               string
	Quantum            int64
	PerInstance        int64
	PoolTotal          int64
	PoolAvailable      int64
	ContractLimit      int64
	ContractUsed       int64
	ContractRemaining  int64
	ContractConfigured bool
}

// Sellable applies every ceiling and names one binding constraint.
// Ties keep the earlier policy: inactive, contract membership, product quota,
// sales limit, then resource quota and pool capacity in kind order.
//
// applyContract is false for an internal view that ignores customer contracts.
func (Policy) Sellable(p model.Product, pools map[model.ResourceKind]model.Pool, contract model.Contract, usage Usage, applyContract bool) Offer {
	reqs := sortedRequirements(p.Requirements)
	offer := Offer{Resources: resourceOffers(p, reqs, pools, contract, usage, applyContract)}
	if !p.Active {
		offer.LimitingFactor = "product_inactive"
		return offer
	}

	sellable := int(^uint(0) >> 1)
	factor := "none"
	if applyContract {
		limit, ok := contract.ProductLimit(p.ID)
		if !ok {
			offer.LimitingFactor = "not_in_contract"
			return offer
		}
		sellable = limit - usage.ProductUsed
		factor = "product_quota"
	}
	if p.SalesLimit != nil {
		left := *p.SalesLimit - usage.SalesUsed
		if left < sellable {
			sellable = left
			factor = "sales_limit"
		}
	}
	for _, req := range reqs {
		pool, found := pools[req.Kind]
		if !found {
			offer.Sellable = 0
			offer.LimitingFactor = "pool_missing:" + string(req.Kind)
			return offer
		}
		quantum := quantumOf(pool)
		if pool.Mode == model.ModeDiscrete && req.Amount%quantum != 0 {
			offer.Sellable = 0
			offer.LimitingFactor = "quantum:" + string(req.Kind)
			return offer
		}
		if applyContract {
			qlim, configured := contract.ResourceLimit(p.RegionID, req.Kind)
			if !configured {
				offer.Sellable = 0
				offer.LimitingFactor = "not_in_contract"
				return offer
			}
			remaining := qlim - usage.ResourceUsed[req.Kind]
			if remaining < 0 {
				remaining = 0
			}
			byQuota := int(remaining / req.Amount)
			if byQuota < sellable {
				sellable = byQuota
				factor = "quota:" + string(req.Kind)
			}
		}
		available := pool.Available()
		if available < 0 {
			available = 0
		}
		byPool := int(available / req.Amount)
		if byPool < sellable {
			sellable = byPool
			factor = "pool:" + string(req.Kind)
		}
	}
	if sellable < 0 {
		sellable = 0
	}
	offer.Sellable = sellable
	offer.LimitingFactor = factor
	return offer
}

func resourceOffers(p model.Product, reqs []model.Requirement, pools map[model.ResourceKind]model.Pool, contract model.Contract, usage Usage, applyContract bool) []ResourceOffer {
	out := make([]ResourceOffer, 0, len(reqs))
	for _, req := range reqs {
		row := ResourceOffer{
			Kind:        req.Kind,
			Unit:        req.Kind.Unit(),
			PerInstance: req.Amount,
		}
		if pool, ok := pools[req.Kind]; ok {
			row.Mode = pool.Mode
			row.Quantum = pool.Quantum
			row.PoolTotal = pool.Total
			row.PoolAvailable = pool.Available()
		}
		if applyContract {
			if lim, ok := contract.ResourceLimit(p.RegionID, req.Kind); ok {
				row.ContractConfigured = true
				row.ContractLimit = lim
				row.ContractUsed = usage.ResourceUsed[req.Kind]
				row.ContractRemaining = lim - row.ContractUsed
				if row.ContractRemaining < 0 {
					row.ContractRemaining = 0
				}
			}
		}
		out = append(out, row)
	}
	return out
}

// Evaluate decides whether a concrete quantity can be reserved.
// The error names the first violated ceiling, in the same order Sellable uses,
// so a refusal and the capacity view agree.
func (Policy) Evaluate(p model.Product, quantity int, pools map[model.ResourceKind]model.Pool, contract model.Contract, usage Usage) error {
	if quantity < 1 || quantity > model.MaxQuantity {
		return model.ErrQuantityInvalid
	}
	if !p.Active {
		return model.ErrProductInactive
	}
	prodLimit, ok := contract.ProductLimit(p.ID)
	if !ok {
		return model.ErrProductNotInContract
	}
	if !fits(int64(usage.ProductUsed), int64(quantity), int64(prodLimit)) {
		return model.ErrProductQuotaExceeded.WithArgs(p.ID, prodLimit, usage.ProductUsed, quantity)
	}
	if p.SalesLimit != nil && !fits(int64(usage.SalesUsed), int64(quantity), int64(*p.SalesLimit)) {
		return model.ErrSalesLimitReached.WithArgs(p.ID, *p.SalesLimit, quantity)
	}
	for _, req := range sortedRequirements(p.Requirements) {
		if req.Amount <= 0 || int64(quantity) > (1<<63-1)/req.Amount {
			return model.ErrAmountOverflow
		}
		need := req.Amount * int64(quantity)
		pool, found := pools[req.Kind]
		if !found {
			return model.ErrPoolNotConfigured.WithArgs(string(req.Kind), p.RegionID)
		}
		quantum := quantumOf(pool)
		if pool.Mode == model.ModeDiscrete && (req.Amount%quantum != 0 || need%quantum != 0) {
			return model.ErrQuantumMismatch.WithArgs(string(req.Kind))
		}
		qlim, configured := contract.ResourceLimit(p.RegionID, req.Kind)
		if !configured {
			return model.ErrResourceNotInContract.WithArgs(string(req.Kind))
		}
		used := usage.ResourceUsed[req.Kind]
		if !fits(used, need, qlim) {
			return model.ErrQuotaExceeded.WithArgs(string(req.Kind), p.RegionID, qlim, used, need)
		}
		if pool.Available() < need {
			return model.ErrInsufficientCapacity.WithArgs(string(req.Kind), p.RegionID, pool.Available(), need)
		}
	}
	return nil
}

// MatchProductPools checks that every product requirement has a pool in the
// same region, and that a discrete pool is consumed in multiples of its quantum.
func (Policy) MatchProductPools(pools []model.Pool, product model.Product) error {
	for _, req := range product.Requirements {
		pool, ok := poolFor(pools, product.RegionID, req.Kind)
		if !ok {
			return model.ErrNoPoolForProduct.WithArgs(string(req.Kind), product.RegionID)
		}

		if pool.Mode == model.ModeDiscrete && req.Amount%quantumOf(pool) != 0 {
			return model.ErrQuantumMismatch.WithArgs(string(req.Kind))
		}
	}

	return nil
}

func poolFor(pools []model.Pool, regionID string, kind model.ResourceKind) (model.Pool, bool) {
	for _, pool := range pools {
		if pool.RegionID == regionID && pool.Kind == kind {
			return pool, true
		}
	}

	return model.Pool{}, false
}

func fits(used, add, limit int64) bool {
	if used < 0 || add < 0 || limit < 0 {
		return false
	}
	if used > limit {
		return false
	}
	return add <= limit-used
}

func quantumOf(p model.Pool) int64 {
	if p.Quantum <= 0 {
		return 1
	}
	return p.Quantum
}

func sortedRequirements(reqs []model.Requirement) []model.Requirement {
	out := append([]model.Requirement(nil), reqs...)
	sort.Slice(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	return out
}
