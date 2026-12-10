package handler

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"payment-gateway/ent"
	reconciliationsvc "payment-gateway/internal/domain/reconciliations/service"
	"payment-gateway/internal/platform/httpx"
)

func (h Handler) BillCoverage(ctx *gin.Context) {
	id, _ := strconv.Atoi(ctx.Query("channel_account_id"))
	from, to := ctx.Query("from"), ctx.Query("to")
	items, err := h.service.ListBillImports(ctx.Request.Context(), id, from, to)
	if errors.Is(err, reconciliationsvc.ErrInvalidWeChatBill) {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.CodeInvalidRequest, "valid account and YYYY-MM-DD date range of up to 31 days required")
		return
	}
	if err != nil {
		httpx.JSONError(ctx, http.StatusInternalServerError, "bill_coverage_failed", "could not list bill coverage")
		return
	}
	present := make(map[string]bool, len(items))
	for _, item := range items {
		present[item.BillDate] = true
	}
	missing := []string{}
	start, _ := time.Parse(time.DateOnly, from)
	for day := start; day.Format(time.DateOnly) <= to; day = day.AddDate(0, 0, 1) {
		if date := day.Format(time.DateOnly); !present[date] {
			missing = append(missing, date)
		}
	}
	httpx.JSONOK(ctx, http.StatusOK, gin.H{"items": items, "missing_dates": missing})
}

func (h Handler) ImportBill(ctx *gin.Context) {
	id, err := strconv.Atoi(ctx.Query("channel_account_id"))
	if err != nil || id <= 0 {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.CodeInvalidRequest, "channel_account_id is required")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(ctx.Writer, ctx.Request.Body, reconciliationsvc.MaxBillBytes))
	if err != nil {
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.CodeInvalidRequest, "invalid trade bill body")
		return
	}
	item, err := h.service.ImportWeChatBill(ctx.Request.Context(), id, ctx.Query("bill_date"), data, ctx.GetInt(httpx.ContextUserID))
	switch {
	case err == nil:
		httpx.JSONOK(ctx, http.StatusOK, gin.H{"bill_import": item})
	case ent.IsNotFound(err):
		httpx.JSONError(ctx, http.StatusNotFound, "channel_account_not_found", "channel account not found")
	case errors.Is(err, reconciliationsvc.ErrInvalidWeChatBill):
		httpx.JSONError(ctx, http.StatusBadRequest, httpx.CodeInvalidRequest, err.Error())
	default:
		httpx.JSONError(ctx, http.StatusInternalServerError, "bill_import_failed", "could not import trade bill")
	}
}
