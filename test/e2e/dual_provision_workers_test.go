//go:build e2e

// Scenario: Two provisioning worker batches claim the same committed allocation concurrently.
// Inputs: One committed allocation; two parallel ProcessProvisionBatch calls.
// Conditions: SKIP LOCKED and lease tokens gate finalize.
// Expected: One allocated row with a single external_resource_id.
package e2e

import (
	"context"
	"sync"
	"testing"
)

func TestDualProvisionWorkers(t *testing.T) {
	e := newEnv(t, envConfig{PublicIPTotal: 4})

	res := e.Client.reserve(e.Catalog.CustomerID, e.Catalog.ProductID, uniqueKey("cr"), uniqueKey("idem"), 1)
	alloc, _ := decodeAllocation(res)
	commit := e.Client.commit(e.Catalog.CustomerID, alloc.ID, uniqueKey("commit"))
	if commit.Status != 200 {
		t.Fatalf("commit: %d", commit.Status)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func() {
			defer wg.Done()
			_, _ = e.Workers.ProcessProvisionBatch(context.Background())
		}()
	}
	wg.Wait()

	got := e.Client.getAllocation(e.Catalog.CustomerID, alloc.ID)
	final, _ := decodeAllocation(got)
	if final.Status != "allocated" {
		t.Fatalf("status=%q", final.Status)
	}
	if e.Resource.provisionCount(alloc.ID) != 1 {
		t.Fatalf("provision calls=%d want 1", e.Resource.provisionCount(alloc.ID))
	}
}
