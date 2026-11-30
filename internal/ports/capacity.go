package ports

import (
	"context"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
)

// CapacityReader returns detached data from one consistent, read-only snapshot.
// The transaction/connection must be released before returning to the caller.
type CapacityReader interface {
	ReadCapacitySnapshot(context.Context, CapacityFilter) (CapacitySnapshot, error)
}

type CapacityPageOptions struct {
	Limit  int
	Cursor string
}

type CapacityPosition struct{ RegionID, Code, ProductID string }

type CapacityFilter struct {
	CustomerID, RegionID, ProductID string
	Limit                           int // includes one lookahead row
	After                           CapacityPosition
}

type CapacityProduct struct {
	Product                model.Product
	SalesUsed, ProductUsed int
}

type CapacitySnapshot struct {
	Products      []CapacityProduct
	Contract      model.Contract
	Pools         map[string]map[model.ResourceKind]model.Pool
	ResourceUsage map[string]map[model.ResourceKind]int64
}
