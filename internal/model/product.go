package model

import (
	"math"
	"sort"
	"strings"
	"time"
)

// Requirement is the per-instance consumption of one resource.
type Requirement struct {
	Kind   ResourceKind `json:"kind"`
	Amount int64        `json:"amount"`
}

// Product is a sellable SKU in exactly one region. Quantity on a request means
// "this many instances". A volume SKU uses amount 1 GiB so quantity is the size.
//
// SalesLimit, when set, caps how many instances may be held or committed at
// once, even when the underlying pools still have room. That is how a scarce
// or introductory SKU is limited differently from other products that share
// the same pools.
type Product struct {
	ID           string
	Code         string
	Name         string
	RegionID     string
	Requirements []Requirement
	SalesLimit   *int
	HoldTTL      time.Duration
	Active       bool
}

const (
	MinHoldTTL  = time.Second
	MaxHoldTTL  = 24 * time.Hour
	MaxQuantity = 1000
)

func NewProduct(id, code, name, regionID string, reqs []Requirement, salesLimit *int, holdTTL time.Duration, active bool) (Product, error) {
	id = strings.TrimSpace(id)
	if err := validateID(id, "product_id"); err != nil {
		return Product{}, err
	}
	code = strings.TrimSpace(code)
	name = strings.TrimSpace(name)
	if code == "" || len(code) > 128 {
		return Product{}, ErrProductCodeInvalid
	}
	if name == "" || len(name) > 200 {
		return Product{}, ErrProductNameInvalid
	}
	regionID = strings.TrimSpace(regionID)
	if err := validateID(regionID, "region_id"); err != nil {
		return Product{}, err
	}
	if holdTTL < MinHoldTTL || holdTTL > MaxHoldTTL {
		return Product{}, ErrHoldTTLInvalid
	}
	if salesLimit != nil && (*salesLimit <= 0 || int64(*salesLimit) > math.MaxInt32) {
		return Product{}, ErrSalesLimitInvalid
	}
	norm, err := normalizeRequirements(reqs)
	if err != nil {
		return Product{}, err
	}
	var limitCopy *int
	if salesLimit != nil {
		v := *salesLimit
		limitCopy = &v
	}
	return Product{
		ID:           id,
		Code:         code,
		Name:         name,
		RegionID:     regionID,
		Requirements: norm,
		SalesLimit:   limitCopy,
		HoldTTL:      holdTTL,
		Active:       active,
	}, nil
}

func normalizeRequirements(reqs []Requirement) ([]Requirement, error) {
	if len(reqs) == 0 {
		return nil, ErrProductResourceRequired
	}
	if len(reqs) > 16 {
		return nil, ErrTooManyResources
	}
	out := append([]Requirement(nil), reqs...)
	sort.Slice(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	for i, r := range out {
		if !r.Kind.Valid() {
			return nil, ErrUnknownRequirementKind
		}
		if r.Amount <= 0 {
			return nil, ErrRequirementAmountInvalid
		}
		if i > 0 && out[i-1].Kind == r.Kind {
			return nil, ErrDuplicateRequirement.WithArgs(string(r.Kind))
		}
	}
	return out, nil
}

// LinesFor freezes the resources a quantity of this product will reserve.
// Lines are sorted by kind so every adapter locks pools in the same order.
func (p Product) LinesFor(quantity int) ([]Line, error) {
	if quantity < 1 || quantity > MaxQuantity {
		return nil, ErrQuantityInvalid
	}
	lines := make([]Line, 0, len(p.Requirements))
	for _, r := range p.Requirements {
		if r.Amount <= 0 || int64(quantity) > math.MaxInt64/r.Amount {
			return nil, ErrAmountOverflow
		}
		lines = append(lines, Line{Kind: r.Kind, Amount: r.Amount * int64(quantity)})
	}
	return lines, nil
}
