//go:build e2e

// Scenario: Wallet and Postgres failures during commit must not oversell or corrupt counters.
// Inputs: (a) commit while wallet returns unavailable; (b) commit with wallet ok and one simulated CommitTx failure, then retry.
// Conditions: allocation stays held on dependency errors; retry succeeds after dependencies recover.
// Expected: No allocated counter move on failure paths; successful retry reaches committed with consistent pools.
package e2e

import (
	"fmt"
	"testing"

	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

func TestDependencyOutageWalletAndPostgres(t *testing.T) {
	t.Run("wallet_unavailable_keeps_held", func(t *testing.T) {
		e := newEnv(t, envConfig{PublicIPTotal: 4})
		e.Wallet.setReserveErr(fmt.Errorf("%w: down", ports.ErrDependencyUnavailable))

		res := e.Client.reserve(e.Catalog.CustomerID, e.Catalog.ProductID, uniqueKey("cr"), uniqueKey("idem"), 1)
		alloc, _ := decodeAllocation(res)

		commit := e.Client.commit(e.Catalog.CustomerID, alloc.ID, uniqueKey("commit"))
		if commit.Status != 503 {
			t.Fatalf("commit status=%d body=%s", commit.Status, commit.Body)
		}

		got := e.Client.getAllocation(e.Catalog.CustomerID, alloc.ID)
		final, _ := decodeAllocation(got)
		if final.Status != "held" {
			t.Fatalf("status=%q want held", final.Status)
		}
		assertPoolCounters(t, e, e.Catalog.LineKind, lineTotal(e, 1), 0)
	})

	t.Run("postgres_commit_fail_then_retry", func(t *testing.T) {
		e := newEnv(t, envConfig{PublicIPTotal: 4, HookAllocRepo: true})

		res := e.Client.reserve(e.Catalog.CustomerID, e.Catalog.ProductID, uniqueKey("cr"), uniqueKey("idem"), 1)
		if res.Status != 201 {
			t.Fatalf("reserve: %d %s", res.Status, res.Body)
		}
		alloc, _ := decodeAllocation(res)

		e.Hook.armFailCommitOnce()
		first := e.Client.commit(e.Catalog.CustomerID, alloc.ID, uniqueKey("commit"))
		if first.Status != 503 && first.Status != 500 {
			t.Fatalf("first commit status=%d body=%s", first.Status, first.Body)
		}

		got := e.Client.getAllocation(e.Catalog.CustomerID, alloc.ID)
		mid, _ := decodeAllocation(got)
		if mid.Status != "held" {
			t.Fatalf("mid status=%q want held", mid.Status)
		}
		assertPoolCounters(t, e, e.Catalog.LineKind, lineTotal(e, 1), 0)

		second := e.Client.commit(e.Catalog.CustomerID, alloc.ID, uniqueKey("commit-retry"))
		if second.Status != 200 {
			t.Fatalf("retry commit status=%d body=%s", second.Status, second.Body)
		}

		final := e.Client.getAllocation(e.Catalog.CustomerID, alloc.ID)
		end, _ := decodeAllocation(final)
		if end.Status != "committed" {
			t.Fatalf("final status=%q", end.Status)
		}
		assertPoolCounters(t, e, e.Catalog.LineKind, 0, lineTotal(e, 1))
	})
}
