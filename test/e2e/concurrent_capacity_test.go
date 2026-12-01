//go:build e2e

// Scenario: Many clients race to reserve a SKU with very limited pool capacity.
// Inputs: 100 concurrent reserve requests, quantity 1, distinct client_request_id and idempotency keys.
// Conditions: public_ip pool total set to 2 via admin PATCH before the race.
// Expected: Exactly 2 holds succeed (201), the rest fail with 409; reserved counter never exceeds 2.
package e2e

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestConcurrentCapacityLimitedPool(t *testing.T) {
	e := newEnv(t, envConfig{PublicIPTotal: 8, ProductQuota: 100})

	patch := e.Client.patchPoolTotal(e.Catalog.RegionID, string(e.Catalog.LineKind), 2000)
	if patch.Status != 200 {
		t.Fatalf("patch pool: status=%d body=%s", patch.Status, patch.Body)
	}

	const n = 100
	var wg sync.WaitGroup
	var ok201 atomic.Int32
	var fail409 atomic.Int32

	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			res := e.Client.reserve(e.Catalog.CustomerID, e.Catalog.ProductID, uniqueKey("cr"), uniqueKey("idem"), 1)
			switch res.Status {
			case 201:
				ok201.Add(1)
			case 409:
				fail409.Add(1)
			default:
				t.Errorf("unexpected status %d body=%s", res.Status, res.Body)
			}
		}(i)
	}
	wg.Wait()

	if ok201.Load() != 2 {
		t.Fatalf("held count: got %d want 2", ok201.Load())
	}
	if fail409.Load() != n-2 {
		t.Fatalf("409 count: got %d want %d", fail409.Load(), n-2)
	}

	assertPoolCounters(t, e, e.Catalog.LineKind, 2000, 0)
	assertPoolInvariants(t, e, e.Catalog.RegionID, e.Catalog.LineKind)
}
