package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"payment-gateway/ent"
	reconciliationsvc "payment-gateway/internal/domain/reconciliations/service"
	"payment-gateway/internal/platform/httpx"
)

type Handler struct{ service reconciliationsvc.Service }

func New(service reconciliationsvc.Service) Handler { return Handler{service: service} }

func (h Handler) List(ctx *gin.Context) {
	result, err := h.service.List(ctx.Request.Context(), reconciliationsvc.ListInput{
		Status: ctx.Query("status"), Channel: ctx.Query("channel"), GatewayOrderNo: ctx.Query("gateway_order_no"),
		Page: httpx.IntQuery(ctx, "page", 1), PageSize: httpx.IntQuery(ctx, "page_size", 20),
	})
	if err != nil {
		httpx.JSONError(ctx, http.StatusInternalServerError, httpx.AdminCodeListPaymentReconciliationsFailed, err.Error())
		return
	}
	httpx.JSONOK(ctx, http.StatusOK, gin.H{"items": result.Items, "total": result.Total, "page": result.Page, "page_size": result.PageSize})
}

func (h Handler) Get(ctx *gin.Context) {
	id, err := strconv.Atoi(ctx.Param("id"))
	if err != nil {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.AdminCodeInvalidReconciliationID, "invalid reconciliation id")
		return
	}
	item, err := h.service.Get(ctx.Request.Context(), id)
	if err != nil {
		httpx.JSONError(ctx, http.StatusNotFound, httpx.AdminCodePaymentReconciliationNotFound, "payment reconciliation not found")
		return
	}
	httpx.JSONOK(ctx, http.StatusOK, gin.H{"payment_reconciliation": item})
}

func (h Handler) Retry(ctx *gin.Context) {
	id, err := strconv.Atoi(ctx.Param("id"))
	if err != nil {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.AdminCodeInvalidReconciliationID, "invalid reconciliation id")
		return
	}
	item, err := h.service.Retry(ctx.Request.Context(), id)
	if err != nil {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.AdminCodeRetryPaymentReconciliationFailed, err.Error())
		return
	}
	httpx.JSONOK(ctx, http.StatusOK, gin.H{"payment_reconciliation": item})
}

func (h Handler) ListDiscrepancies(ctx *gin.Context) {
	result, err := h.service.ListDiscrepancies(ctx.Request.Context(), reconciliationsvc.DiscrepancyListInput{
		Status: ctx.Query("status"), Kind: ctx.Query("kind"), Channel: ctx.Query("channel"), GatewayOrderNo: ctx.Query("gateway_order_no"), Page: httpx.IntQuery(ctx, "page", 1), PageSize: httpx.IntQuery(ctx, "page_size", 20),
	})
	if err != nil {
		httpx.JSONError(ctx, http.StatusInternalServerError, httpx.AdminCodeListPaymentReconciliationsFailed, err.Error())
		return
	}
	httpx.JSONOK(ctx, http.StatusOK, gin.H{"items": result.Items, "total": result.Total, "page": result.Page, "page_size": result.PageSize})
}

func (h Handler) ListCloseChecks(ctx *gin.Context) {
	result, err := h.service.ListCloseChecks(ctx.Request.Context(), reconciliationsvc.CloseCheckListInput{
		Status: ctx.Query("status"), Channel: ctx.Query("channel"), GatewayOrderNo: ctx.Query("gateway_order_no"),
		ChannelAccountID: httpx.IntQuery(ctx, "channel_account_id", 0), Page: httpx.IntQuery(ctx, "page", 1), PageSize: httpx.IntQuery(ctx, "page_size", 20),
	})
	if err != nil {
		httpx.JSONError(ctx, http.StatusInternalServerError, httpx.CodeInternalError, "list payment close checks failed")
		return
	}
	httpx.JSONOK(ctx, http.StatusOK, result)
}

func (h Handler) GetDiscrepancy(ctx *gin.Context) {
	id, err := strconv.Atoi(ctx.Param("id"))
	if err != nil {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.AdminCodeInvalidReconciliationID, "invalid discrepancy id")
		return
	}
	detail, err := h.service.GetDiscrepancyDetail(ctx.Request.Context(), id)
	if err != nil {
		if ent.IsNotFound(err) {
			httpx.JSONError(ctx, http.StatusNotFound, httpx.AdminCodePaymentReconciliationNotFound, "payment discrepancy not found")
		} else {
			httpx.JSONError(ctx, http.StatusInternalServerError, httpx.CodeInternalError, "payment discrepancy detail failed")
		}
		return
	}
	var order gin.H
	if detail.Order != nil {
		order = gin.H{"id": detail.Order.ID, "gateway_order_no": detail.Order.GatewayOrderNo, "status": detail.Order.Status, "amount": detail.Order.Amount, "currency": detail.Order.Currency, "closed_at": detail.Order.ClosedAt, "paid_at": detail.Order.PaidAt}
	}
	var delivery gin.H
	if detail.WebhookDelivery != nil {
		delivery = gin.H{"id": detail.WebhookDelivery.ID, "status": detail.WebhookDelivery.Status, "delivery_no": detail.WebhookDelivery.DeliveryNo, "succeeded_at": detail.WebhookDelivery.SucceededAt}
	}
	httpx.JSONOK(ctx, http.StatusOK, gin.H{"payment_discrepancy": detail.Discrepancy, "actions": detail.Actions, "order": order, "webhook_delivery": delivery})
}

func (h Handler) ApplyDiscrepancyAction(ctx *gin.Context) {
	id, err := strconv.Atoi(ctx.Param("id"))
	if err != nil || id <= 0 {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.CodeInvalidRequest, "invalid discrepancy id")
		return
	}
	operator, _ := ctx.Get(httpx.ContextUserID)
	operatorID, ok := operator.(int)
	if !ok || operatorID <= 0 {
		httpx.JSONError(ctx, http.StatusUnauthorized, "unauthorized", "operator identity is required")
		return
	}
	var input reconciliationsvc.DiscrepancyActionInput
	if err := ctx.ShouldBindJSON(&input); err != nil {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.CodeInvalidRequest, "invalid discrepancy action")
		return
	}
	item, action, err := h.service.ApplyDiscrepancyAction(ctx.Request.Context(), id, operatorID, input)
	switch {
	case err == nil:
		httpx.JSONOK(ctx, http.StatusOK, gin.H{"payment_discrepancy": item, "action": action})
	case errors.Is(err, reconciliationsvc.ErrDiscrepancyConflict):
		httpx.JSONError(ctx, http.StatusConflict, httpx.CodeIdempotencyConflict, err.Error())
	case errors.Is(err, reconciliationsvc.ErrDiscrepancyActionInvalid), errors.Is(err, reconciliationsvc.ErrDiscrepancyConfirmationRequired), errors.Is(err, reconciliationsvc.ErrDiscrepancyEvidenceRequired):
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.CodeInvalidRequest, err.Error())
	case ent.IsNotFound(err):
		httpx.JSONError(ctx, http.StatusNotFound, httpx.AdminCodePaymentReconciliationNotFound, "payment discrepancy not found")
	default:
		httpx.JSONError(ctx, http.StatusBadGateway, httpx.CodeChannelResponseError, "unable to verify or save discrepancy action")
	}
}
