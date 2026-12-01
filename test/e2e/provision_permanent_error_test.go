//go:build e2e

// Scenario: Permanent provision error from the resource service.
// Inputs: Committed allocation; resource provisioner returns ErrProvisionPermanent.
// Conditions: provisioning worker runs once.
// Expected: Status remains committed; pool allocated counter stays positive until an operator release.
package e2e

import (
	"context"
	"testing"
)

func TestProvisionPermanentError(t *testing.T) {
	e := newEnv(t, envConfig{PublicIPTotal: 4})
	e.Resource.setMode(resourcePermanent)

	res := e.Client.reserve(e.Catalog.CustomerID, e.Catalog.ProductID, uniqueKey("cr"), uniqueKey("idem"), 1)
	if res.Status != 201 {
		t.Fatalf("reserve: %d %s", res.Status, res.Body)
	}
	alloc, _ := decodeAllocation(res)
	commit := e.Client.commit(e.Catalog.CustomerID, alloc.ID, uniqueKey("commit"))
	if commit.Status != 200 {
		t.Fatalf("commit: %d %s", commit.Status, commit.Body)
	}

	_, _ = e.Workers.ProcessProvisionBatch(context.Background())

	got := e.Client.getAllocation(e.Catalog.CustomerID, alloc.ID)
	final, _ := decodeAllocation(got)
	if final.Status != "committed" {
		t.Fatalf("status=%q want committed", final.Status)
	}
	assertPoolCounters(t, e, e.Catalog.LineKind, 0, lineTotal(e, 1))
	if u := resourceUsage(t, e, e.Catalog.LineKind); u != lineTotal(e, 1) {
		t.Fatalf("resource usage: got %d want 1", u)
	}
}
