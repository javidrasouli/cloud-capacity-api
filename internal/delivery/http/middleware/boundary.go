package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"runtime/debug"
	"time"

	"go.uber.org/zap"

	"github.com/javidrasouli/cloud-capacity-api/internal/logger"
	"github.com/javidrasouli/cloud-capacity-api/internal/model"
)

type requestIDKey struct{}

func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

func Boundary(log *zap.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := r.Header.Get("X-Request-Id")
		if id == "" {
			var random [8]byte
			_, _ = rand.Read(random[:])
			id = hex.EncodeToString(random[:])
		}
		w.Header().Set("X-Request-Id", id)
		writer := &statusWriter{ResponseWriter: w}
		r = r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id))
		reqLog := logger.WithRequestContext(log, id, r.Method+" "+r.URL.Path)
		defer func() {
			if recovered := recover(); recovered != nil {
				if recovered == http.ErrAbortHandler {
					panic(recovered)
				}
				reqLog.Error("panic",
					zap.Any("err", recovered),
					zap.ByteString("panic_stack", debug.Stack()),
				)
				if writer.status == 0 {
					resp, status := model.GetErrorResponse(model.ErrInternalServerError, "fa")
					writer.Header().Set("Content-Type", "application/json")
					writer.WriteHeader(status)
					_ = json.NewEncoder(writer).Encode(resp)
				}
			}
			status := writer.status
			if status == 0 {
				status = http.StatusOK
			}
			fields := []zap.Field{
				zap.String("method", r.Method),
				zap.String("path", r.URL.Path),
				zap.Int("status", status),
				zap.Int64("duration_ms", time.Since(start).Milliseconds()),
			}
			if traceID := writer.Header().Get("X-Trace-Id"); traceID != "" {
				fields = append(fields, zap.String("trace_id", traceID))
			}
			reqLog.Info("http", fields...)
		}()
		next.ServeHTTP(writer, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
		w.ResponseWriter.WriteHeader(code)
	}
}

func (w *statusWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
