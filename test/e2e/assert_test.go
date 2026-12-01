//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
)

var idCounter atomic.Uint64

func waitAllocationStatus(t *testing.T, e *env, allocationID string, statuses ...string) allocationResp {
	t.Helper()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		res := e.Client.getAllocation(e.Catalog.CustomerID, allocationID)
		if res.Status == http.StatusOK {
			alloc, err := decodeAllocation(res)
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			for _, want := range statuses {
				if alloc.Status == want {
					return alloc
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}

	res := e.Client.getAllocation(e.Catalog.CustomerID, allocationID)
	t.Fatalf("status not reached: http=%d body=%s want one of %v", res.Status, res.Body, statuses)
	return allocationResp{}
}

func assertPoolInvariants(t *testing.T, e *env, regionID string, kind model.ResourceKind) {
	t.Helper()

	pool, err := e.Pools.Get(context.Background(), regionID, kind)
	if err != nil {
		t.Fatalf("get pool: %v", err)
	}
	if pool.Reserved < 0 || pool.Allocated < 0 {
		t.Fatalf("negative counters: reserved=%d allocated=%d", pool.Reserved, pool.Allocated)
	}
	if pool.Reserved+pool.Allocated > pool.Total {
		t.Fatalf("oversold pool %s: total=%d reserved=%d allocated=%d", kind, pool.Total, pool.Reserved, pool.Allocated)
	}
}

func lineTotal(e *env, quantity int) int64 {
	return e.Catalog.LineAmount * int64(quantity)
}

func resourceUsage(t *testing.T, e *env, kind model.ResourceKind) int64 {
	t.Helper()

	usage, err := e.Customers.ResourceUsage(context.Background(), e.Catalog.CustomerID, e.Catalog.RegionID)
	if err != nil {
		t.Fatalf("resource usage: %v", err)
	}
	return usage[kind]
}

func assertPoolCounters(t *testing.T, e *env, kind model.ResourceKind, wantReserved, wantAllocated int64) {
	t.Helper()

	pool, err := e.Pools.Get(context.Background(), e.Catalog.RegionID, kind)
	if err != nil {
		t.Fatalf("get pool: %v", err)
	}
	if pool.Reserved != wantReserved || pool.Allocated != wantAllocated {
		t.Fatalf("pool counters: got reserved=%d allocated=%d want reserved=%d allocated=%d", pool.Reserved, pool.Allocated, wantReserved, wantAllocated)
	}
}

func uniqueKey(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, idCounter.Add(1))
}
