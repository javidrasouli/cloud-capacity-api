//go:build e2e

package e2e

import (
	"context"
	"sync"

	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

type fakeWallet struct {
	mu sync.Mutex

	reserveErr error
	decline    bool
}

func newFakeWallet() *fakeWallet {
	return &fakeWallet{}
}

func (w *fakeWallet) setReserveErr(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.reserveErr = err
}

func (w *fakeWallet) setDecline(decline bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.decline = decline
}

func (w *fakeWallet) Reserve(ctx context.Context, _ ports.WalletAuthorization) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.reserveErr != nil {
		return false, w.reserveErr
	}
	if w.decline {
		return false, nil
	}
	return true, nil
}

func (w *fakeWallet) Notify(context.Context, ports.WalletOutcome) error {
	return nil
}

type resourceMode int

const (
	resourceDefault resourceMode = iota
	resourcePermanent
	resourceTransient
	resourceProvisionThenLookup
)

type fakeResource struct {
	mu sync.Mutex

	mode           resourceMode
	byAlloc        map[string]string
	provisionCalls map[string]int
}

func newFakeResource() *fakeResource {
	return &fakeResource{
		byAlloc:        make(map[string]string),
		provisionCalls: make(map[string]int),
	}
}

func (r *fakeResource) setMode(mode resourceMode) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mode = mode
}

func (r *fakeResource) provisionCount(allocationID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.provisionCalls[allocationID]
}

func (r *fakeResource) externalID(allocationID string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byAlloc[allocationID]
}

func (r *fakeResource) Provision(_ context.Context, req ports.ProvisionRequest) (ports.ProvisionResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	switch r.mode {
	case resourcePermanent:
		return ports.ProvisionResult{}, ports.ErrProvisionPermanent
	case resourceTransient:
		return ports.ProvisionResult{}, ports.ErrProvisionAmbiguous
	}

	r.provisionCalls[req.AllocationID]++
	ext := "res_" + req.AllocationID
	r.byAlloc[req.AllocationID] = ext
	return ports.ProvisionResult{ExternalResourceID: ext}, nil
}

func (r *fakeResource) Lookup(_ context.Context, req ports.ResourceLookupRequest) (ports.ResourceLookupResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	id, ok := r.byAlloc[req.AllocationID]
	if !ok {
		if req.ExternalResourceID != "" {
			return ports.ResourceLookupResult{Outcome: ports.ResourceExists, ExternalResourceID: req.ExternalResourceID}, nil
		}
		return ports.ResourceLookupResult{Outcome: ports.ResourceNotFound}, nil
	}
	return ports.ResourceLookupResult{Outcome: ports.ResourceExists, ExternalResourceID: id}, nil
}
