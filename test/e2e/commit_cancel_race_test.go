//go:build e2e

// Scenario: Commit and cancel run at the same time for one open hold.
// Inputs: One successful reserve; concurrent commit and cancel with different idempotency keys.
// Conditions: Wallet accepts; sufficient pool capacity for a single instance.
// Expected: Terminal status is either committed or cancelled/expired, not both; pool counters stay consistent.
package e2e

import (
	"sync"
	"testing"
)

func TestCommitCancelRace(t *testing.T) {
	e := newEnv(t, envConfig{PublicIPTotal: 4})

	res := e.Client.reserve(e.Catalog.CustomerID, e.Catalog.ProductID, uniqueKey("cr"), uniqueKey("idem"), 1)
	if res.Status != 201 {
		t.Fatalf("reserve: %d %s", res.Status, res.Body)
	}
	alloc, err := decodeAllocation(res)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	var wg sync.WaitGroup
	var commitStatus, cancelStatus int

	wg.Add(2)
	go func() {
		defer wg.Done()
		r := e.Client.commit(e.Catalog.CustomerID, alloc.ID, uniqueKey("commit"))
		commitStatus = r.Status
	}()
	go func() {
		defer wg.Done()
		r := e.Client.cancel(e.Catalog.CustomerID, alloc.ID, uniqueKey("cancel"))
		cancelStatus = r.Status
	}()
	wg.Wait()

	got := e.Client.getAllocation(e.Catalog.CustomerID, alloc.ID)
	final, err := decodeAllocation(got)
	if err != nil {
		t.Fatalf("decode final: %v", err)
	}

	switch final.Status {
	case "committed":
		if commitStatus != 200 {
			t.Fatalf("commit status=%d", commitStatus)
		}
		assertPoolCounters(t, e, e.Catalog.LineKind, 0, lineTotal(e, 1))
	case "cancelled", "expired":
		if cancelStatus != 200 {
			t.Fatalf("cancel status=%d", cancelStatus)
		}
		assertPoolCounters(t, e, e.Catalog.LineKind, 0, 0)
	default:
		t.Fatalf("unexpected final status %q (commit=%d cancel=%d)", final.Status, commitStatus, cancelStatus)
	}

	assertPoolInvariants(t, e, e.Catalog.RegionID, e.Catalog.LineKind)
}
