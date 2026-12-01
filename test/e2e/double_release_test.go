//go:build e2e

// Scenario: Replayed cancel must not release reserved capacity twice.
// Inputs: One held allocation; cancel twice with the same idempotency key.
// Conditions: sufficient pool capacity; wallet not involved before commit.
// Expected: First cancel frees reserved counters; replayed cancel succeeds without changing pools again.
package e2e

import (
	"testing"
)

func TestDoubleReleasePrevention(t *testing.T) {
	e := newEnv(t, envConfig{PublicIPTotal: 4})

	res := e.Client.reserve(e.Catalog.CustomerID, e.Catalog.ProductID, uniqueKey("cr"), uniqueKey("idem"), 1)
	if res.Status != 201 {
		t.Fatalf("reserve: %d", res.Status)
	}
	alloc, _ := decodeAllocation(res)
	assertPoolCounters(t, e, e.Catalog.LineKind, lineTotal(e, 1), 0)

	idem := uniqueKey("cancel")
	first := e.Client.cancel(e.Catalog.CustomerID, alloc.ID, idem)
	if first.Status != 200 {
		t.Fatalf("first cancel: %d %s", first.Status, first.Body)
	}
	waitAllocationStatus(t, e, alloc.ID, "cancelled", "expired")
	assertPoolCounters(t, e, e.Catalog.LineKind, 0, 0)

	second := e.Client.cancel(e.Catalog.CustomerID, alloc.ID, idem)
	if second.Status != 200 {
		t.Fatalf("replayed cancel: %d %s", second.Status, second.Body)
	}
	if second.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("expected Idempotent-Replayed on replayed cancel")
	}
	assertPoolCounters(t, e, e.Catalog.LineKind, 0, 0)
	assertPoolInvariants(t, e, e.Catalog.RegionID, e.Catalog.LineKind)
}
