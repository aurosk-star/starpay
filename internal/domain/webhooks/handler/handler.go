package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"payment-gateway/ent"
	webhookrepo "payment-gateway/internal/domain/webhooks/repository"
	webhooksvc "payment-gateway/internal/domain/webhooks/service"
	"payment-gateway/internal/platform/httpx"
)

type Handler struct {
	service webhooksvc.Service
}

type retryDeliveryRequest struct {
	Reason string `json:"reason"`
}

func New(service webhooksvc.Service) Handler {
	return Handler{service: service}
}

func (h Handler) ListDeliveries(ctx *gin.Context) {
	result, err := h.service.ListDeliveries(ctx.Request.Context(), webhooksvc.ListDeliveriesInput{
		AppID:          ctx.Query("app_id"),
		EventType:      ctx.Query("event_type"),
		Status:         ctx.Query("status"),
		ResourceType:   ctx.Query("resource_type"),
		ResourceID:     ctx.Query("resource_id"),
		GatewayOrderNo: ctx.Query("gateway_order_no"),
		RefundNo:       ctx.Query("refund_no"),
		Page:           httpx.IntQuery(ctx, "page", 1),
		PageSize:       httpx.IntQuery(ctx, "page_size", 20),
	})
	if err != nil {
		httpx.JSONError(ctx, http.StatusInternalServerError, httpx.AdminCodeListWebhookDeliveriesFailed, err.Error())
		return
	}
	httpx.JSONOK(ctx, http.StatusOK, gin.H{
		"items":     result.Items,
		"total":     result.Total,
		"page":      result.Page,
		"page_size": result.PageSize,
	})
}

func (h Handler) GetDelivery(ctx *gin.Context) {
	id, err := strconv.Atoi(ctx.Param("id"))
	if err != nil {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.AdminCodeInvalidDeliveryID, "invalid delivery id")
		return
	}
	delivery, err := h.service.GetDelivery(ctx.Request.Context(), id)
	if err != nil {
		if ent.IsNotFound(err) {
			httpx.JSONError(ctx, http.StatusNotFound, httpx.AdminCodeWebhookDeliveryNotFound, "webhook delivery not found")
		} else {
			httpx.JSONError(ctx, http.StatusInternalServerError, httpx.AdminCodeListWebhookDeliveriesFailed, "could not load webhook delivery")
		}
		return
	}
	eventID, err := h.service.GetDeliveryEventID(ctx.Request.Context(), delivery)
	if err != nil {
		httpx.JSONError(ctx, http.StatusInternalServerError, httpx.AdminCodeListWebhookDeliveriesFailed, "could not load webhook event")
		return
	}
	retries, err := h.service.ListDeliveryRetries(ctx.Request.Context(), id)
	if err != nil {
		httpx.JSONError(ctx, http.StatusInternalServerError, httpx.AdminCodeListWebhookDeliveriesFailed, "could not load webhook retry history")
		return
	}
	replays, err := h.service.ListDeliveryReplays(ctx.Request.Context(), id)
	if err != nil {
		httpx.JSONError(ctx, http.StatusInternalServerError, httpx.AdminCodeListWebhookDeliveriesFailed, "could not load webhook replay history")
		return
	}
	httpx.JSONOK(ctx, http.StatusOK, gin.H{
		"webhook_delivery": delivery,
		"event_public_id":  eventID,
		"retries":          retries,
		"replays":          replays,
		"can_replay":       canReplayDelivery(ctx) && delivery.Status == "succeeded" && delivery.SucceededAt != nil,
	})
}

func (h Handler) RetryDelivery(ctx *gin.Context) {
	id, err := strconv.Atoi(ctx.Param("id"))
	if err != nil {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.AdminCodeInvalidDeliveryID, "invalid delivery id")
		return
	}
	var request retryDeliveryRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.AdminCodeRetryWebhookDeliveryFailed, "retry reason is required")
		return
	}
	operatorID := ctx.GetInt(httpx.ContextUserID)
	if operatorID <= 0 {
		httpx.JSONError(ctx, http.StatusUnauthorized, httpx.AdminCodeRetryWebhookDeliveryFailed, "operator identity is required")
		return
	}
	delivery, err := h.service.RetryDelivery(ctx.Request.Context(), id, webhooksvc.RetryDeliveryInput{OperatorID: operatorID, Reason: request.Reason})
	if err != nil {
		switch {
		case ent.IsNotFound(err):
			httpx.JSONError(ctx, http.StatusNotFound, httpx.AdminCodeWebhookDeliveryNotFound, "webhook delivery not found")
		case errors.Is(err, webhookrepo.ErrDeliveryNotRetryable):
			httpx.JSONError(ctx, http.StatusConflict, httpx.AdminCodeRetryWebhookDeliveryFailed, err.Error())
		case errors.Is(err, webhooksvc.ErrRetryReasonRequired), errors.Is(err, webhooksvc.ErrRetryReasonTooLong):
			httpx.JSONError(ctx, http.StatusBadRequest, httpx.AdminCodeRetryWebhookDeliveryFailed, err.Error())
		default:
			httpx.JSONError(ctx, http.StatusInternalServerError, httpx.AdminCodeRetryWebhookDeliveryFailed, "could not retry webhook delivery")
		}
		return
	}
	httpx.JSONOK(ctx, http.StatusOK, gin.H{"webhook_delivery": delivery})
}
