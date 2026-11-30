package middleware

import (
	"errors"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/telemetry"
)

const metricsKey = "metrics"

func Telemetry(m *telemetry.Metrics) gin.HandlerFunc {
	tracer := otel.Tracer("github.com/javidrasouli/cloud-capacity-api/internal/delivery/http")
	return func(c *gin.Context) {
		if m != nil {
			c.Set(metricsKey, m)
		}

		path := c.Request.URL.Path
		if path == "/healthz" || path == "/readyz" {
			c.Next()
			return
		}

		ctx, span := tracer.Start(c.Request.Context(), c.Request.Method)
		defer span.End()

		c.Request = c.Request.WithContext(ctx)
		if span.SpanContext().HasTraceID() {
			c.Header("X-Trace-Id", span.SpanContext().TraceID().String())
		}

		start := time.Now()
		c.Next()

		route := c.FullPath()
		if route == "" {
			route = "unknown"
		}
		status := c.Writer.Status()
		if status == 0 {
			status = 200
		}

		span.SetName(c.Request.Method + " " + route)
		span.SetAttributes(
			attribute.String("http.request.method", c.Request.Method),
			attribute.String("http.route", route),
			attribute.Int("http.response.status_code", status),
		)
		if status >= 500 {
			span.SetStatus(codes.Error, strconv.Itoa(status))
		}
		m.RecordHTTP(ctx, c.Request.Method, route, status, time.Since(start))
	}
}

func RecordAPIError(c *gin.Context, err error) {
	value, ok := c.Get(metricsKey)
	if !ok || err == nil {
		return
	}
	m, ok := value.(*telemetry.Metrics)
	if !ok {
		return
	}
	m.RecordAPIError(c.Request.Context(), apiErrorCode(err))
}

func apiErrorCode(err error) string {
	var et model.ErrorType
	if errors.As(err, &et) && et.ErrorCode != 0 {
		return strconv.Itoa(et.ErrorCode)
	}
	return "unexpected"
}
