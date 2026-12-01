//go:build e2e

// Scenario: Same idempotency key after the idempotency row TTL has passed.
// Inputs: Reserve, wait for key expiry, sweep cleanup, second reserve with same key and client_request_id.
// Conditions: IdempotencyTTL 500ms; durable client_request_id uniqueness keeps the original allocation.
// Expected: Second call does not create a second hold; same allocation id is returned.
package e2e

import (
	"context"
	"testing"
	"time"
)

func TestIdempotencyAfterTTLClientRequestRecovery(t *testing.T) {
	e := newEnv(t, envConfig{
		PublicIPTotal:  4,
		IdempotencyTTL: 500 * time.Millisecond,
	})

	idem := uniqueKey("idem")
	cr := uniqueKey("cr")

	first := e.Client.reserve(e.Catalog.CustomerID, e.Catalog.ProductID, cr, idem, 1)
	if first.Status != 201 {
		t.Fatalf("first: %d %s", first.Status, first.Body)
	}
	a1, _ := decodeAllocation(first)

	time.Sleep(700 * time.Millisecond)
	_, _ = e.Workers.Sweep(context.Background(), 10)

	second := e.Client.reserve(e.Catalog.CustomerID, e.Catalog.ProductID, cr, idem, 1)
	if second.Status != 200 && second.Status != 201 {
		t.Fatalf("second: %d %s", second.Status, second.Body)
	}
	a2, _ := decodeAllocation(second)
	if a1.ID != a2.ID {
		t.Fatalf("expected same allocation, got %s vs %s", a1.ID, a2.ID)
	}

	assertPoolCounters(t, e, e.Catalog.LineKind, lineTotal(e, 1), 0)
}
