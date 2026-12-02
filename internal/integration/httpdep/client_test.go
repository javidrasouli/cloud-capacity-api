package httpdep

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

func TestLookupEmptyOKIsUnknown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c, err := New(srv.URL, srv.Client(), 1, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}

	got, err := c.Lookup(context.Background(), ports.ResourceLookupRequest{AllocationID: "alloc-1"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != ports.ResourceUnknown {
		t.Fatalf("outcome=%s", got.Outcome)
	}
	if got.ExternalResourceID != "" {
		t.Fatalf("id=%q", got.ExternalResourceID)
	}
}

func TestLookupNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c, err := New(srv.URL, srv.Client(), 1, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}

	got, err := c.Lookup(context.Background(), ports.ResourceLookupRequest{AllocationID: "alloc-1"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != ports.ResourceNotFound {
		t.Fatalf("outcome=%s", got.Outcome)
	}
}

func TestReserveKeyIncludesAttempt(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Idempotency-Key")
		_, _ = io.WriteString(w, `{"reserved":true}`)
	}))
	defer srv.Close()

	c, err := New(srv.URL, srv.Client(), 1, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}

	ok, err := c.Reserve(context.Background(), ports.WalletAuthorization{
		AllocationID: "alloc-1",
		Attempt:      2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("reserved=false")
	}
	if got != "alloc-1:2" {
		t.Fatalf("key=%q", got)
	}
}
