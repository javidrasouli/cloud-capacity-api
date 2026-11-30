package telemetry

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.37.0"
)

type Config struct {
	ServiceName    string
	ServiceVersion string
	Environment    string
	Endpoint       string
}

func Setup(ctx context.Context, cfg Config) (func(context.Context) error, *Metrics, error) {
	res := resource.NewWithAttributes(
		semconv.SchemaURL,
		semconv.ServiceName(cfg.ServiceName),
		semconv.ServiceVersion(cfg.ServiceVersion),
		semconv.DeploymentEnvironmentName(cfg.Environment),
	)

	host, insecure, err := otlpTarget(cfg.Endpoint)
	if err != nil {
		return nil, nil, err
	}

	tracerProvider, err := newTracerProvider(ctx, res, host, insecure)
	if err != nil {
		return nil, nil, err
	}
	meterProvider, err := newMeterProvider(ctx, res, host, insecure)
	if err != nil {
		_ = tracerProvider.Shutdown(ctx)
		return nil, nil, err
	}
	loggerProvider, err := newLoggerProvider(ctx, res, host, insecure)
	if err != nil {
		_ = tracerProvider.Shutdown(ctx)
		_ = meterProvider.Shutdown(ctx)
		return nil, nil, err
	}

	otel.SetTracerProvider(tracerProvider)
	otel.SetMeterProvider(meterProvider)
	otel.SetLoggerProvider(loggerProvider)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	metrics, err := newMetrics(meterProvider.Meter("github.com/javidrasouli/cloud-capacity-api"))
	if err != nil {
		_ = shutdownProviders(ctx, tracerProvider, meterProvider, loggerProvider)
		return nil, nil, err
	}

	shutdown := func(ctx context.Context) error {
		return shutdownProviders(ctx, tracerProvider, meterProvider, loggerProvider)
	}
	return shutdown, metrics, nil
}

func otlpTarget(endpoint string) (host string, insecure bool, err error) {
	if endpoint == "" {
		return "", false, nil
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", false, fmt.Errorf("OTEL_EXPORTER_OTLP_ENDPOINT must be an HTTP or HTTPS URL")
	}
	return parsed.Host, parsed.Scheme == "http", nil
}

func newTracerProvider(ctx context.Context, res *resource.Resource, host string, insecure bool) (*sdktrace.TracerProvider, error) {
	opts := []sdktrace.TracerProviderOption{sdktrace.WithResource(res)}
	if host != "" {
		client := []otlptracehttp.Option{otlptracehttp.WithEndpoint(host)}
		if insecure {
			client = append(client, otlptracehttp.WithInsecure())
		}
		exporter, err := otlptracehttp.New(ctx, client...)
		if err != nil {
			return nil, err
		}
		opts = append(opts, sdktrace.WithBatcher(exporter))
	}
	return sdktrace.NewTracerProvider(opts...), nil
}

func newMeterProvider(ctx context.Context, res *resource.Resource, host string, insecure bool) (*sdkmetric.MeterProvider, error) {
	opts := []sdkmetric.Option{sdkmetric.WithResource(res)}
	if host != "" {
		client := []otlpmetrichttp.Option{otlpmetrichttp.WithEndpoint(host)}
		if insecure {
			client = append(client, otlpmetrichttp.WithInsecure())
		}
		exporter, err := otlpmetrichttp.New(ctx, client...)
		if err != nil {
			return nil, err
		}
		opts = append(opts, sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exporter, sdkmetric.WithInterval(10*time.Second))))
	}
	return sdkmetric.NewMeterProvider(opts...), nil
}

func newLoggerProvider(ctx context.Context, res *resource.Resource, host string, insecure bool) (*sdklog.LoggerProvider, error) {
	opts := []sdklog.LoggerProviderOption{sdklog.WithResource(res)}
	if host != "" {
		client := []otlploghttp.Option{otlploghttp.WithEndpoint(host)}
		if insecure {
			client = append(client, otlploghttp.WithInsecure())
		}
		exporter, err := otlploghttp.New(ctx, client...)
		if err != nil {
			return nil, err
		}
		opts = append(opts, sdklog.WithProcessor(sdklog.NewBatchProcessor(exporter)))
	}
	return sdklog.NewLoggerProvider(opts...), nil
}

func shutdownProviders(ctx context.Context, tracer *sdktrace.TracerProvider, meter *sdkmetric.MeterProvider, logs *sdklog.LoggerProvider) error {
	return errors.Join(tracer.Shutdown(ctx), meter.Shutdown(ctx), logs.Shutdown(ctx))
}
