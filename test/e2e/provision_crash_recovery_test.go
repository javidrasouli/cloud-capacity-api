//go:build e2e

// Scenario: Worker crashes after external provision succeeds but before MarkAllocated.
// Inputs: Committed allocation; first provision batch fails MarkAllocated once.
// Conditions: fake resource records provision; alloc repo hook simulates crash; lease expires; second batch uses lookup.
// Expected: Single allocated status and one external resource id; provision called at most once effectively.
package e2e

import (
	"context"
	"testing"
	"time"
)

func TestProvisionCrashRecovery(t *testing.T) {
	e := newEnv(t, envConfig{PublicIPTotal: 4, HookAllocRepo: true})
	e.Hook.armFailMarkAllocatedOnce()

	res := e.Client.reserve(e.Catalog.CustomerID, e.Catalog.ProductID, uniqueKey("cr"), uniqueKey("idem"), 1)
	if res.Status != 201 {
		t.Fatalf("reserve: %d", res.Status)
	}
	alloc, _ := decodeAllocation(res)

	commit := e.Client.commit(e.Catalog.CustomerID, alloc.ID, uniqueKey("commit"))
	if commit.Status != 200 {
		t.Fatalf("commit: %d %s", commit.Status, commit.Body)
	}

	_, _ = e.Workers.ProcessProvisionBatch(context.Background())
	time.Sleep(3 * time.Second)

	_, _ = e.Workers.ProcessProvisionBatch(context.Background())

	got := e.Client.getAllocation(e.Catalog.CustomerID, alloc.ID)
	final, _ := decodeAllocation(got)
	if final.Status != "allocated" {
		t.Fatalf("status=%q", final.Status)
	}
	if e.Resource.provisionCount(alloc.ID) > 1 {
		t.Fatalf("provision calls=%d want <=1", e.Resource.provisionCount(alloc.ID))
	}
	if ext := e.Resource.externalID(alloc.ID); ext == "" {
		t.Fatalf("missing external resource id")
	}

	assertPoolCounters(t, e, e.Catalog.LineKind, 0, lineTotal(e, 1))
}
