package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/javidrasouli/cloud-capacity-api/internal/delivery/http/middleware"
	"github.com/javidrasouli/cloud-capacity-api/internal/logger"
	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

func pathValue(c *gin.Context, name string) string {
	// Gin's unescaping uses query semantics. A plus in a path is literal.
	value, _ := url.PathUnescape(c.Param(name))
	return value
}

func callFrom(c *gin.Context) ports.Call {
	actor := c.GetHeader("X-Actor")
	if actor == "" {
		actor = "api"
	}
	lang := c.Query("lang")
	if lang == "" {
		lang = "fa"
	}
	return ports.Call{Actor: actor, RequestID: middleware.RequestID(c.Request.Context()), Lang: lang}
}

func writeErr(c *gin.Context, log *zap.Logger, err error) {
	w := c.Writer
	reqID := middleware.RequestID(c.Request.Context())
	reqLog := logger.WithRequestContext(log, reqID, c.Request.Method+" "+c.Request.URL.Path)
	lang := c.Query("lang")
	if lang == "" {
		lang = "fa"
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(c.Request.Context().Err(), context.DeadlineExceeded) {
		reqLog.Warn("request timed out", zap.Error(err))
		middleware.RecordAPIError(c, model.ErrRequestTimeout)
		writeCatalog(w, model.ErrRequestTimeout, lang)
		return
	}

	if errors.Is(err, ports.ErrBusy) ||
		errors.Is(err, ports.ErrRetryableTx) ||
		errors.Is(err, ports.ErrClientRequestTaken) ||
		errors.Is(err, ports.ErrDependencyUnavailable) {
		reqLog.Warn("transaction retry exhausted", zap.Error(err))
		w.Header().Set("Retry-After", "1")
		middleware.RecordAPIError(c, model.ErrServiceBusy)
		writeCatalog(w, model.ErrServiceBusy, lang)
		return
	}

	if !model.IsCustomError(err) {
		reqLog.Error("request failed", zap.Error(err))
	}
	middleware.RecordAPIError(c, err)
	resp, status := model.GetErrorResponse(err, lang)
	writeJSON(w, status, resp)
}

func writeCatalog(w http.ResponseWriter, err model.ErrorType, lang string) {
	resp, status := model.GetErrorResponse(err, lang)
	writeJSON(w, status, resp)
}

func writeResult(w http.ResponseWriter, res ports.Result) {
	if res.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	if res.AllocationID != "" {
		w.Header().Set("Location", "/v1/allocations/"+res.AllocationID)
	}
	w.Header().Set("Content-Type", "application/json")
	status := res.HTTPStatus
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = w.Write(res.Body)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func decode(r *http.Request, dst any) error {
	const maxBody = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(raw) == 0 || len(raw) > maxBody {
		return model.ErrInvalidRequestBody
	}
	if string(bytes.TrimSpace(raw)) == "null" {
		return model.ErrJSONObjectRequired
	}
	if err := validateJSONKeys(raw); err != nil {
		return model.ErrInvalidRequestBody
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return model.ErrInvalidRequestBody
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return model.ErrInvalidRequestBody
	}
	return nil
}

func validateJSONKeys(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var value func(json.Token) error
	value = func(token json.Token) error {
		delim, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]struct{}{}
			for dec.More() {
				keyToken, err := dec.Token()
				if err != nil {
					return err
				}
				key, ok := keyToken.(string)
				if !ok {
					return errors.New("invalid object key")
				}
				if _, exists := seen[key]; exists {
					return errors.New("duplicate object key")
				}
				seen[key] = struct{}{}
				next, err := dec.Token()
				if err != nil {
					return err
				}
				if err := value(next); err != nil {
					return err
				}
			}
			_, err := dec.Token()
			return err
		case '[':
			for dec.More() {
				next, err := dec.Token()
				if err != nil {
					return err
				}
				if err := value(next); err != nil {
					return err
				}
			}
			_, err := dec.Token()
			return err
		default:
			return errors.New("unexpected delimiter")
		}
	}
	token, err := dec.Token()
	if err != nil {
		return err
	}
	if err := value(token); err != nil {
		return err
	}
	_, err = dec.Token()
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return errors.New("trailing JSON value")
	}
	return err
}
