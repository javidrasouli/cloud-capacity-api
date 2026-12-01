package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/javidrasouli/cloud-capacity-api/internal/delivery/http/dto"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

type HealthHandler struct {
	svc       ports.Readiness
	log       *zap.Logger
	accepting func() bool
}

func NewHealthHandler(svc ports.Readiness, log *zap.Logger, accepting func() bool) *HealthHandler {
	return &HealthHandler{svc: svc, log: log, accepting: accepting}
}

// Health godoc
// @Summary Liveness
// @Description Reports that the process is up. It does not check Postgres.
// @Tags health
// @Produce json
// @Success 200 {object} dto.StatusResponse
// @Router /healthz [get]
func (h *HealthHandler) Health(c *gin.Context) {
	writeJSON(c.Writer, http.StatusOK, dto.StatusResponse{Status: "ok"})
}

// Ready godoc
// @Summary Readiness
// @Description Reports that the process is accepting traffic and Postgres answers.
// @Tags health
// @Produce json
// @Success 200 {object} dto.StatusResponse
// @Failure 503 {object} dto.StatusResponse
// @Router /readyz [get]
func (h *HealthHandler) Ready(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	if !h.accepting() {
		writeJSON(c.Writer, http.StatusServiceUnavailable, dto.StatusResponse{Status: "unavailable"})
		return
	}
	if err := h.svc.Ready(ctx); err != nil {
		h.log.Error("ready check failed", zap.Error(err))
		writeJSON(c.Writer, http.StatusServiceUnavailable, dto.StatusResponse{Status: "unavailable"})
		return
	}
	writeJSON(c.Writer, http.StatusOK, dto.StatusResponse{Status: "ok"})
}
