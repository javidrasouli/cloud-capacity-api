package model

import (
	"math"
	"strings"
)

// Customer is the contract holder. Authentication is intentionally out of
// scope: callers present a customer id that an upstream gateway has already
// authenticated.
type Customer struct {
	ID   string
	Name string
}

func NewCustomer(id, name string) (Customer, error) {
	id = strings.TrimSpace(id)
	if err := validateID(id, "customer_id"); err != nil {
		return Customer{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return Customer{}, ErrCustomerNameInvalid
	}
	return Customer{ID: id, Name: name}, nil
}

// ResourceQuota caps how much of one resource, in one region, a customer may
// hold or have committed at the same time. Held capacity counts, otherwise a
// customer could reserve past the contract and only fail at commit.
type ResourceQuota struct {
	RegionID string
	Kind     ResourceKind
	Limit    int64
}

// ProductQuota caps how many instances of one SKU the customer may have in
// held or committed state. Missing product quota means the SKU is not in the
// contract. Resource quotas are a second, independent ceiling.
type ProductQuota struct {
	ProductID string
	Limit     int
}

// Contract is the customer's current commercial envelope.
type Contract struct {
	CustomerID     string
	ResourceQuotas []ResourceQuota
	ProductQuotas  []ProductQuota
}

func NewContract(customerID string, resources []ResourceQuota, products []ProductQuota) (Contract, error) {
	customerID = strings.TrimSpace(customerID)
	if err := validateID(customerID, "customer_id"); err != nil {
		return Contract{}, err
	}

	resourceQuotas, err := normalizeResourceQuotas(resources)
	if err != nil {
		return Contract{}, err
	}

	productQuotas, err := normalizeProductQuotas(products)
	if err != nil {
		return Contract{}, err
	}

	return Contract{
		CustomerID:     customerID,
		ResourceQuotas: resourceQuotas,
		ProductQuotas:  productQuotas,
	}, nil
}

func normalizeResourceQuotas(resources []ResourceQuota) ([]ResourceQuota, error) {
	out := make([]ResourceQuota, 0, len(resources))
	seen := map[string]struct{}{}
	for _, q := range resources {
		q.RegionID = strings.TrimSpace(q.RegionID)
		if err := validateID(q.RegionID, "region_id"); err != nil {
			return nil, err
		}
		if !q.Kind.Valid() {
			return nil, ErrUnknownContractKind
		}
		if q.Limit < 0 {
			return nil, ErrResourceQuotaNegative
		}

		key := q.RegionID + "/" + string(q.Kind)
		if _, ok := seen[key]; ok {
			return nil, ErrDuplicateResourceQuota.WithArgs(key)
		}
		seen[key] = struct{}{}
		out = append(out, q)
	}
	return out, nil
}

func normalizeProductQuotas(products []ProductQuota) ([]ProductQuota, error) {
	out := make([]ProductQuota, 0, len(products))
	seen := map[string]struct{}{}
	for _, q := range products {
		q.ProductID = strings.TrimSpace(q.ProductID)
		if err := validateID(q.ProductID, "product_id"); err != nil {
			return nil, err
		}
		if q.Limit < 0 || int64(q.Limit) > math.MaxInt32 {
			return nil, ErrProductQuotaRange
		}

		if _, ok := seen[q.ProductID]; ok {
			return nil, ErrDuplicateProductQuota.WithArgs(q.ProductID)
		}
		seen[q.ProductID] = struct{}{}
		out = append(out, q)
	}
	return out, nil
}

func (c Contract) ResourceLimit(region string, kind ResourceKind) (int64, bool) {
	for _, q := range c.ResourceQuotas {
		if q.RegionID == region && q.Kind == kind {
			return q.Limit, true
		}
	}
	return 0, false
}

func (c Contract) ProductLimit(productID string) (int, bool) {
	for _, q := range c.ProductQuotas {
		if q.ProductID == productID {
			return q.Limit, true
		}
	}
	return 0, false
}
