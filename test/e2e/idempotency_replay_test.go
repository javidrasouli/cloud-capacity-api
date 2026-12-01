//go:build e2e

// Scenario: Duplicate reserve with the same idempotency key and body.
// Inputs: Two POST /v1/allocations with identical customer, product, quantity, client_request_id, and Idempotency-Key.
// Conditions: First request succeeds while capacity is available.
// Expected: First response 201; second 200 with Idempotent-Replayed true and the same allocation id.
package e2e

import (
	"testing"
)

func TestIdempotencyReplaySameKey(t *testing.T) {
	e := newEnv(t, envConfig{PublicIPTotal: 4})

	idem := uniqueKey("idem")
	cr := uniqueKey("cr")

	first := e.Client.reserve(e.Catalog.CustomerID, e.Catalog.ProductID, cr, idem, 1)
	if first.Status != 201 {
		t.Fatalf("first: %d %s", first.Status, first.Body)
	}
	a1, _ := decodeAllocation(first)

	second := e.Client.reserve(e.Catalog.CustomerID, e.Catalog.ProductID, cr, idem, 1)
	if second.Status != 200 {
		t.Fatalf("second: %d %s", second.Status, second.Body)
	}
	if second.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("missing Idempotent-Replayed header")
	}
	a2, _ := decodeAllocation(second)
	if a1.ID != a2.ID {
		t.Fatalf("allocation ids differ: %s vs %s", a1.ID, a2.ID)
	}

	assertPoolCounters(t, e, e.Catalog.LineKind, lineTotal(e, 1), 0)
}
