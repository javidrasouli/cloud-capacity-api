//go:build e2e

// Scenario: Commit races with hold expiry (sweep / due lifecycle).
// Inputs: Reserve with a very short hold TTL; concurrent commit and sweep.
// Conditions: HOLD_TTL_OVERRIDE 50ms; wallet accepts commits.
// Expected: Allocation ends committed or expired; pool counters match the terminal status.
package e2e

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestCommitExpireRace(t *testing.T) {
	e := newEnv(t, envConfig{
		PublicIPTotal:   4,
		HoldTTLOverride: 50 * time.Millisecond,
	})

	res := e.Client.reserve(e.Catalog.CustomerID, e.Catalog.ProductID, uniqueKey("cr"), uniqueKey("idem"), 1)
	if res.Status != 201 {
		t.Fatalf("reserve: %d %s", res.Status, res.Body)
	}
	alloc, _ := decodeAllocation(res)

	time.Sleep(80 * time.Millisecond)

	var commitStatus int
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		commitStatus = e.Client.commit(e.Catalog.CustomerID, alloc.ID, uniqueKey("commit")).Status
	}()
	go func() {
		defer wg.Done()
		_, _ = e.Workers.Sweep(context.Background(), 10)
	}()
	wg.Wait()

	final := waitAllocationStatus(t, e, alloc.ID, "committed", "expired", "cancelled")

	switch final.Status {
	case "committed":
		if commitStatus != 200 {
			t.Fatalf("commit status=%d", commitStatus)
		}
		assertPoolCounters(t, e, e.Catalog.LineKind, 0, lineTotal(e, 1))
	case "expired", "cancelled":
		assertPoolCounters(t, e, e.Catalog.LineKind, 0, 0)
	default:
		t.Fatalf("unexpected status %q", final.Status)
	}

	assertPoolInvariants(t, e, e.Catalog.RegionID, e.Catalog.LineKind)
}
