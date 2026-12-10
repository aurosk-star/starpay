package handler

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/gin-gonic/gin"

	"payment-gateway/ent"
	webhooksvc "payment-gateway/internal/domain/webhooks/service"
	"payment-gateway/internal/platform/httpx"
)

func (h Handler) ReplayDelivery(ctx *gin.Context) {
	id, err := strconv.Atoi(ctx.Param("id"))
	if err != nil || id <= 0 {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.AdminCodeInvalidDeliveryID, "invalid delivery id")
		return
	}
	operatorID := ctx.GetInt(httpx.ContextUserID)
	if operatorID <= 0 {
		httpx.JSONError(ctx, http.StatusUnauthorized, httpx.AdminCodeRetryWebhookDeliveryFailed, "operator identity is required")
		return
	}
	if !canReplayDelivery(ctx) {
		httpx.JSONError(ctx, http.StatusForbidden, "forbidden", "only super administrators can replay successful deliveries")
		return
	}
	var request struct {
		OperationID string `json:"operation_id"`
		Reason      string `json:"reason"`
	}
	if err := ctx.ShouldBindJSON(&request); err != nil {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.AdminCodeRetryWebhookDeliveryFailed, "replay operation ID and reason are required")
		return
	}
	replay, err := h.service.ReplayDelivery(ctx.Request.Context(), id, webhooksvc.ReplayDeliveryInput{
		OperatorID: operatorID, OperationID: request.OperationID, Reason: request.Reason,
	})
	if err != nil {
		switch {
		case ent.IsNotFound(err):
			httpx.JSONError(ctx, http.StatusNotFound, httpx.AdminCodeWebhookDeliveryNotFound, "webhook delivery not found")
		case errors.Is(err, webhooksvc.ErrDeliveryNotReplayable), errors.Is(err, webhooksvc.ErrReplayConflict), errors.Is(err, webhooksvc.ErrReplayInProgress):
			httpx.JSONError(ctx, http.StatusConflict, httpx.AdminCodeRetryWebhookDeliveryFailed, err.Error())
		case errors.Is(err, webhooksvc.ErrRetryReasonRequired), errors.Is(err, webhooksvc.ErrRetryReasonTooLong), errors.Is(err, webhooksvc.ErrReplayOperationID):
			httpx.JSONError(ctx, http.StatusBadRequest, httpx.AdminCodeRetryWebhookDeliveryFailed, err.Error())
		default:
			httpx.JSONError(ctx, http.StatusInternalServerError, httpx.AdminCodeRetryWebhookDeliveryFailed, "could not record webhook replay outcome")
		}
		return
	}
	httpx.JSONOK(ctx, http.StatusOK, gin.H{"replay": replay})
}

func canReplayDelivery(ctx *gin.Context) bool {
	actorRoles, _ := ctx.Get(httpx.ContextRoles)
	roles, _ := actorRoles.([]string)
	return slices.Contains(roles, "super_admin")
}
