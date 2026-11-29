package handler

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	webhooksvc "payment-gateway/internal/domain/webhooks/service"
	"payment-gateway/internal/platform/httpx"
)

type Handler struct {
	service webhooksvc.Service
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
		httpx.JSONError(ctx, http.StatusNotFound, httpx.AdminCodeWebhookDeliveryNotFound, "webhook delivery not found")
		return
	}
	httpx.JSONOK(ctx, http.StatusOK, gin.H{"webhook_delivery": delivery})
}

func (h Handler) RetryDelivery(ctx *gin.Context) {
	id, err := strconv.Atoi(ctx.Param("id"))
	if err != nil {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.AdminCodeInvalidDeliveryID, "invalid delivery id")
		return
	}
	delivery, err := h.service.RetryDelivery(ctx.Request.Context(), id)
	if err != nil {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.AdminCodeRetryWebhookDeliveryFailed, err.Error())
		return
	}
	httpx.JSONOK(ctx, http.StatusOK, gin.H{"webhook_delivery": delivery})
}
