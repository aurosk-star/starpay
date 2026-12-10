package handler

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"payment-gateway/ent"
	webhooksvc "payment-gateway/internal/domain/webhooks/service"
	"payment-gateway/internal/platform/httpx"
)

func (h Handler) AuditHistory(ctx *gin.Context) {
	from, fromErr := time.Parse(time.RFC3339, ctx.Query("from"))
	to, toErr := time.Parse(time.RFC3339, ctx.Query("to"))
	if fromErr != nil || toErr != nil {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.CodeInvalidRequest, "from and to must be RFC3339 timestamps")
		return
	}
	result, err := h.service.AuditHistory(ctx.Request.Context(), webhooksvc.HistoryInput{
		EventType: ctx.Query("event_type"), From: from, To: to,
		AfterID: httpx.IntQuery(ctx, "after_id", 0), Limit: httpx.IntQuery(ctx, "limit", 100),
	})
	if err != nil {
		h.historyError(ctx, err)
		return
	}
	httpx.JSONOK(ctx, http.StatusOK, result)
}

func (h Handler) RepairHistory(ctx *gin.Context) {
	var request struct {
		EventType     string `json:"event_type" binding:"required"`
		ID            int    `json:"id" binding:"required,gt=0"`
		ConfirmTarget string `json:"confirm_target" binding:"required"`
	}
	if err := ctx.ShouldBindJSON(&request); err != nil {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.CodeInvalidRequest, "event_type, id and confirm_target are required")
		return
	}
	delivery, err := h.service.RepairHistory(ctx.Request.Context(), request.EventType, request.ID, request.ConfirmTarget)
	if err != nil {
		h.historyError(ctx, err)
		return
	}
	httpx.JSONOK(ctx, http.StatusOK, gin.H{"webhook_delivery": delivery})
}

func (h Handler) historyError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, webhooksvc.ErrHistoryScope):
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.CodeInvalidRequest, err.Error())
	case errors.Is(err, webhooksvc.ErrHistoryTargetChanged):
		httpx.JSONError(ctx, http.StatusConflict, "webhook_target_unconfirmed", err.Error())
	case ent.IsNotFound(err):
		httpx.JSONError(ctx, http.StatusNotFound, "webhook_history_not_found", "resource not found")
	default:
		httpx.JSONError(ctx, http.StatusInternalServerError, "webhook_history_failed", "webhook history operation failed")
	}
}
