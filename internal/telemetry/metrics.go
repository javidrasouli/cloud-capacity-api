package telemetry

import (
	"context"
	"strconv"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type Metrics struct {
	httpRequests      metric.Int64Counter
	httpDuration      metric.Float64Histogram
	apiErrors         metric.Int64Counter
	allocationOps     metric.Int64Counter
	provisionResults  metric.Int64Counter
	provisionDuration metric.Float64Histogram
	reconcileResults  metric.Int64Counter
	sweepExpired      metric.Int64Counter
}

func newMetrics(meter metric.Meter) (*Metrics, error) {
	httpRequests, err := meter.Int64Counter("http.server.requests",
		metric.WithDescription("HTTP requests by method, route, and status"),
	)
	if err != nil {
		return nil, err
	}

	httpDuration, err := meter.Float64Histogram("http.server.duration",
		metric.WithDescription("HTTP request latency"),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5),
	)
	if err != nil {
		return nil, err
	}

	apiErrors, err := meter.Int64Counter("api.errors",
		metric.WithDescription("API errors by catalog code"),
	)
	if err != nil {
		return nil, err
	}

	allocationOps, err := meter.Int64Counter("allocation.ops",
		metric.WithDescription("Allocation mutations by operation and result"),
	)
	if err != nil {
		return nil, err
	}

	provisionResults, err := meter.Int64Counter("provision.results",
		metric.WithDescription("Provision attempts by result"),
	)
	if err != nil {
		return nil, err
	}

	provisionDuration, err := meter.Float64Histogram("provision.duration",
		metric.WithDescription("Time to provision one allocation"),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 15),
	)
	if err != nil {
		return nil, err
	}

	reconcileResults, err := meter.Int64Counter("reconcile.results",
		metric.WithDescription("Reconciliation outcomes"),
	)
	if err != nil {
		return nil, err
	}

	sweepExpired, err := meter.Int64Counter("sweep.expired",
		metric.WithDescription("Holds expired by the sweep"),
	)
	if err != nil {
		return nil, err
	}

	return &Metrics{
		httpRequests:      httpRequests,
		httpDuration:      httpDuration,
		apiErrors:         apiErrors,
		allocationOps:     allocationOps,
		provisionResults:  provisionResults,
		provisionDuration: provisionDuration,
		reconcileResults:  reconcileResults,
		sweepExpired:      sweepExpired,
	}, nil
}

func (m *Metrics) RecordHTTP(ctx context.Context, method, route string, status int, d time.Duration) {
	if m == nil {
		return
	}
	if route == "" {
		route = "unknown"
	}
	attrs := metric.WithAttributes(
		attribute.String("method", method),
		attribute.String("route", route),
		attribute.String("status", strconv.Itoa(status)),
	)
	m.httpRequests.Add(ctx, 1, attrs)
	m.httpDuration.Record(ctx, d.Seconds(), attrs)
}

func (m *Metrics) RecordAPIError(ctx context.Context, code string) {
	if m == nil {
		return
	}
	if code == "" {
		code = "unexpected"
	}
	m.apiErrors.Add(ctx, 1, metric.WithAttributes(attribute.String("code", code)))
}

func (m *Metrics) RecordAllocation(ctx context.Context, op, result string) {
	if m == nil {
		return
	}
	m.allocationOps.Add(ctx, 1, metric.WithAttributes(
		attribute.String("op", op),
		attribute.String("result", result),
	))
}

func (m *Metrics) RecordProvision(ctx context.Context, result string, d time.Duration) {
	if m == nil {
		return
	}
	attrs := metric.WithAttributes(attribute.String("result", result))
	m.provisionResults.Add(ctx, 1, attrs)
	m.provisionDuration.Record(ctx, d.Seconds(), attrs)
}

func (m *Metrics) AddReconcile(ctx context.Context, result string, n int) {
	if m == nil || n <= 0 {
		return
	}
	m.reconcileResults.Add(ctx, int64(n), metric.WithAttributes(attribute.String("result", result)))
}

func (m *Metrics) AddSweepExpired(ctx context.Context, n int) {
	if m == nil || n <= 0 {
		return
	}
	m.sweepExpired.Add(ctx, int64(n))
}
