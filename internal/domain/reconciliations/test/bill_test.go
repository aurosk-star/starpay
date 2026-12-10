package reconciliationstest

import (
	"errors"
	"testing"
	"time"

	reconciliationsvc "payment-gateway/internal/domain/reconciliations/service"
)

func TestWeChatBillImportFindsClosedPaymentAndDeduplicates(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, _, order, account := seedPendingBoundOrder(t, "bill_closed", now.Add(time.Hour))
	defer client.Close()
	ctx := t.Context()
	if _, err := client.ChannelAccount.UpdateOneID(account.ID).SetChannel("wechat").SetConfig(map[string]any{"mch_id": "1234567890"}).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.PaymentOrder.UpdateOneID(order.ID).SetChannel("wechat").SetStatus("closed").SetClosedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	bill := []byte("交易时间,商户号,微信订单号,商户订单号,交易状态,货币种类,应结订单金额,订单金额\n" +
		"`2026-12-10 10:00:00,`1234567890,`wx_trade,`" + order.GatewayOrderNo + ",`SUCCESS,`CNY,`0.01,`99.00\n" +
		wechatSuccessTotals + "`1,`0.01,`0.00,`99.00\n")
	service := reconciliationsvc.New(client)
	first, err := service.ImportWeChatBill(ctx, account.ID, "2026-12-10", bill)
	if err != nil || first.RowCount != 1 || first.DiscrepancyCount != 1 {
		t.Fatalf("bill import = %#v, err=%v", first, err)
	}
	repeated, err := service.ImportWeChatBill(ctx, account.ID, "2026-12-10", bill)
	if err != nil || repeated.ID != first.ID {
		t.Fatalf("repeat bill import = %#v, err=%v", repeated, err)
	}
	count, err := client.PaymentDiscrepancy.Query().Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("discrepancy count=%d, err=%v", count, err)
	}
}

func TestWeChatBillUsesGrossOrderAmountInsteadOfSettlementAmount(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, _, order, account := seedPendingBoundOrder(t, "bill_gross_amount", now.Add(time.Hour))
	defer client.Close()
	ctx := t.Context()
	if _, err := client.ChannelAccount.UpdateOneID(account.ID).SetChannel("wechat").SetConfig(map[string]any{"mch_id": "1234567890"}).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.PaymentOrder.UpdateOneID(order.ID).SetChannel("wechat").SetStatus("closed").SetClosedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	bill := []byte("交易时间,商户号,微信订单号,商户订单号,交易状态,货币种类,应结订单金额,订单金额\n" +
		"`2026-12-10 10:00:00,`1234567890,`wx_gross,`" + order.GatewayOrderNo + ",`SUCCESS,`CNY,`95.00,`99.00\n" +
		wechatSuccessTotals + "`1,`95.00,`0.00,`99.00\n")
	if _, err := reconciliationsvc.New(client).ImportWeChatBill(ctx, account.ID, "2026-12-10", bill); err != nil {
		t.Fatalf("ImportWeChatBill() error = %v", err)
	}
	discrepancy, err := client.PaymentDiscrepancy.Query().Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if discrepancy.ReportedAmount == nil || *discrepancy.ReportedAmount != order.Amount {
		t.Fatalf("reported amount = %v, want gross order amount %d (not settlement amount)", discrepancy.ReportedAmount, order.Amount)
	}
}

func TestWeChatBillRejectsPaymentWithoutGrossOrderAmount(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, _, order, account := seedPendingBoundOrder(t, "bill_missing_gross_amount", now.Add(time.Hour))
	defer client.Close()
	ctx := t.Context()
	if _, err := client.ChannelAccount.UpdateOneID(account.ID).SetChannel("wechat").SetConfig(map[string]any{"mch_id": "1234567890"}).Save(ctx); err != nil {
		t.Fatal(err)
	}
	bill := []byte("交易时间,商户号,微信订单号,商户订单号,交易状态,货币种类,应结订单金额,微信退款单号,商户退款单号,退款金额\n" +
		"`2026-12-10 10:00:00,`1234567890,`wx_missing_gross,`" + order.GatewayOrderNo + ",`SUCCESS,`CNY,`95.00,,,\n" +
		wechatSuccessTotals + "`1,`95.00,`0.00,`99.00\n")
	_, err := reconciliationsvc.New(client).ImportWeChatBill(ctx, account.ID, "2026-12-10", bill)
	if !errors.Is(err, reconciliationsvc.ErrInvalidWeChatBill) {
		t.Fatalf("ImportWeChatBill() error = %v, want invalid bill without gross amount", err)
	}
}

func TestWeChatOfficialBillMatchesGrossRefundAndValidatesTotals(t *testing.T) {
	client, _, order, account := seedPendingBoundOrder(t, "bill_official_totals", time.Now().Add(time.Hour))
	defer client.Close()
	ctx := t.Context()
	if _, err := client.ChannelAccount.UpdateOneID(account.ID).SetChannel("wechat").SetConfig(map[string]any{"mch_id": "1234567890"}).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.PaymentOrder.UpdateOneID(order.ID).SetChannel("wechat").SetStatus("closed").Save(ctx); err != nil {
		t.Fatal(err)
	}
	prefix := "交易时间,商户号,微信订单号,商户订单号,交易状态,货币种类,应结订单金额,微信退款单号,商户退款单号,退款金额,订单金额,申请退款金额,退款申请时间,退款成功时间,退款状态\n" +
		"`2026-12-09 10:00:00,`1234567890,`wx_trade,`" + order.GatewayOrderNo + ",`REFUND,`CNY,`95.00,`wx_refund_1,`merchant_refund_1,`5.00,`99.00,`6.00,`2026-12-10 10:00:00,`2026-12-10 11:00:00,`SUCCESS\n" +
		"总交易单数,应结订单总金额,退款总金额,充值券退款总金额,手续费总金额,订单总金额,申请退款总金额\n"
	svc := reconciliationsvc.New(client)
	if _, err := svc.ImportWeChatBill(ctx, account.ID, "2026-12-10", []byte(prefix+"`1,`95.00,`5.00,`0.00,`0.00,`99.00,`7.00\n")); !errors.Is(err, reconciliationsvc.ErrInvalidWeChatBill) {
		t.Fatalf("inconsistent gross refund total: %v", err)
	}
	if _, err := svc.ImportWeChatBill(ctx, account.ID, "2026-12-10", []byte(prefix+"`1,`95.00,`5.00,`0.00,`0.00,`99.00,`6.00\n")); err != nil {
		t.Fatal(err)
	}
	item, err := client.PaymentDiscrepancy.Query().Only(ctx)
	if err != nil || item.ReportedAmount == nil || *item.ReportedAmount != 600 {
		t.Fatalf("expected gross refund amount of 600: item=%v err=%v", item, err)
	}
}

func TestWeChatBillRefundUsesGrossAmountAndInitiationDate(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, _, order, account := seedPendingBoundOrder(t, "bill_refund_amount", now.Add(time.Hour))
	defer client.Close()
	ctx := t.Context()
	if _, err := client.ChannelAccount.UpdateOneID(account.ID).SetChannel("wechat").SetConfig(map[string]any{"mch_id": "1234567890"}).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.PaymentOrder.UpdateOneID(order.ID).SetChannel("wechat").SetStatus("closed").SetClosedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	bill := []byte("交易时间,商户号,微信订单号,商户订单号,交易状态,货币种类,应结订单金额,微信退款单号,商户退款单号,退款金额,订单金额,申请退款金额,退款成功时间,退款状态\n" +
		"`2026-12-10 10:00:00,`1234567890,`wx_refund,`" + order.GatewayOrderNo + ",`REFUND,`CNY,`0.00,`wx_refund_1,`merchant_refund_1,`5.00,`0.00,`6.00,`2026-12-11 11:00:00,`SUCCESS\n" +
		wechatFullTotals + "`1,`0.00,`5.00,`0.00,`0.00,`0.00,`6.00\n")
	if _, err := reconciliationsvc.New(client).ImportWeChatBill(ctx, account.ID, "2026-12-10", bill); err != nil {
		t.Fatalf("ImportWeChatBill() error = %v", err)
	}
	discrepancy, err := client.PaymentDiscrepancy.Query().Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if discrepancy.ReportedAmount == nil || *discrepancy.ReportedAmount != 600 {
		t.Fatalf("reported refund amount = %v, want gross refund amount 600", discrepancy.ReportedAmount)
	}
}

func TestWeChatBillRejectsRefundWithUnknownStatus(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, _, order, account := seedPendingBoundOrder(t, "bill_refund_pending", now.Add(time.Hour))
	defer client.Close()
	ctx := t.Context()
	if _, err := client.ChannelAccount.UpdateOneID(account.ID).SetChannel("wechat").SetConfig(map[string]any{"mch_id": "1234567890"}).Save(ctx); err != nil {
		t.Fatal(err)
	}
	bill := []byte("交易时间,商户号,微信订单号,商户订单号,交易状态,货币种类,应结订单金额,微信退款单号,商户退款单号,退款金额,订单金额,申请退款金额,退款成功时间,退款状态\n" +
		"`2026-12-10 10:00:00,`1234567890,`wx_refund,`" + order.GatewayOrderNo + ",`REFUND,`CNY,`0.00,`wx_refund_1,`merchant_refund_1,`5.00,`0.00,`6.00,`,UNKNOWN\n" +
		wechatFullTotals + "`1,`0.00,`5.00,`0.00,`0.00,`0.00,`6.00\n")
	_, err := reconciliationsvc.New(client).ImportWeChatBill(ctx, account.ID, "2026-12-10", bill)
	if !errors.Is(err, reconciliationsvc.ErrInvalidWeChatBill) {
		t.Fatalf("ImportWeChatBill() error = %v, want invalid bill", err)
	}
}

func TestWeChatBillRefundWithMissingIdentifiersDoesNotMatchEmptyRefund(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, _, order, account := seedPendingBoundOrder(t, "bill_refund_missing_identifiers", now.Add(time.Hour))
	defer client.Close()
	ctx := t.Context()
	if _, err := client.ChannelAccount.UpdateOneID(account.ID).SetChannel("wechat").SetConfig(map[string]any{"mch_id": "1234567890"}).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.PaymentOrder.UpdateOneID(order.ID).SetChannel("wechat").SetStatus("paid").Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Refund.Create().SetRefundNo("").SetAppID(order.AppID).
		SetPaymentOrderID(order.ID).SetGatewayOrderNo(order.GatewayOrderNo).SetMerchantOrderNo(order.MerchantOrderNo).
		SetMerchantRefundNo("old_merchant_refund").SetChannel("wechat").SetChannelAccountID(account.ID).
		SetChannelTradeNo(order.ChannelTradeNo).SetChannelRefundNo("wx_other_refund").SetAmount(500).SetCurrency("CNY").SetStatus("succeeded").Save(ctx); err != nil {
		t.Fatal(err)
	}
	bill := []byte("交易时间,商户号,微信订单号,商户订单号,交易状态,货币种类,应结订单金额,微信退款单号,商户退款单号,退款金额,订单金额,申请退款金额,退款成功时间,退款状态\n" +
		"`2026-12-10 10:00:00,`1234567890,`wx_trade,`" + order.GatewayOrderNo + ",`REFUND,`CNY,`0.00,`0,`0,`5.00,`0.00,`5.00,`2026-12-10 11:00:00,`SUCCESS\n" +
		wechatFullTotals + "`1,`0.00,`5.00,`0.00,`0.00,`0.00,`5.00\n")
	if _, err := reconciliationsvc.New(client).ImportWeChatBill(ctx, account.ID, "2026-12-10", bill); err != nil {
		t.Fatalf("ImportWeChatBill() error = %v", err)
	}
	count, err := client.PaymentDiscrepancy.Query().Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("discrepancy count=%d err=%v, want one discrepancy for unmatchable refund", count, err)
	}
	discrepancy, err := client.PaymentDiscrepancy.Query().Only(ctx)
	if err != nil || discrepancy.Kind != "bill_refund_missing" {
		t.Fatalf("discrepancy kind=%q err=%v, want bill_refund_missing instead of matching an empty merchant refund number", discrepancy.Kind, err)
	}
}

func TestWeChatBillRejectsRefundWithoutGrossRefundAmount(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, _, order, account := seedPendingBoundOrder(t, "bill_refund_missing_success_time", now.Add(time.Hour))
	defer client.Close()
	ctx := t.Context()
	if _, err := client.ChannelAccount.UpdateOneID(account.ID).SetChannel("wechat").SetConfig(map[string]any{"mch_id": "1234567890"}).Save(ctx); err != nil {
		t.Fatal(err)
	}
	bill := []byte("交易时间,商户号,微信订单号,商户订单号,交易状态,货币种类,应结订单金额,微信退款单号,商户退款单号,退款金额,订单金额,退款状态\n" +
		"`2026-12-10 10:00:00,`1234567890,`wx_refund_missing_gross,`" + order.GatewayOrderNo + ",`REFUND,`CNY,`0.00,`wx_refund_2,`merchant_refund_2,`5.00,`0.00,`SUCCESS\n" +
		wechatFullTotals + "`1,`0.00,`5.00,`0.00,`0.00,`0.00,`5.00\n")
	_, err := reconciliationsvc.New(client).ImportWeChatBill(ctx, account.ID, "2026-12-10", bill)
	if !errors.Is(err, reconciliationsvc.ErrInvalidWeChatBill) {
		t.Fatalf("ImportWeChatBill() error = %v, want invalid bill without gross refund amount", err)
	}
}

func TestWeChatBillRejectsDuplicateHeaders(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, _, order, account := seedPendingBoundOrder(t, "bill_duplicate_headers", now.Add(time.Hour))
	defer client.Close()
	ctx := t.Context()
	if _, err := client.ChannelAccount.UpdateOneID(account.ID).SetChannel("wechat").SetConfig(map[string]any{"mch_id": "1234567890"}).Save(ctx); err != nil {
		t.Fatal(err)
	}
	bill := []byte("交易时间,商户号,微信订单号,商户订单号,交易状态,货币种类,应结订单金额,微信退款单号,商户退款单号,退款金额,订单金额,订单金额\n" +
		"`2026-12-10 10:00:00,`1234567890,`wx_duplicate,`" + order.GatewayOrderNo + ",`SUCCESS,`CNY,`99.00,,,,`99.00,`99.00\n" +
		wechatSuccessTotals + "`1,`99.00,`0.00,`99.00\n")
	_, err := reconciliationsvc.New(client).ImportWeChatBill(ctx, account.ID, "2026-12-10", bill)
	if !errors.Is(err, reconciliationsvc.ErrInvalidWeChatBill) {
		t.Fatal("parser accepted ambiguous duplicate amount headers")
	}
}

func TestWeChatBillReimportRefreshesExistingBillEvidence(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, _, order, account := seedPendingBoundOrder(t, "bill_revision", now.Add(time.Hour))
	defer client.Close()
	ctx := t.Context()
	if _, err := client.ChannelAccount.UpdateOneID(account.ID).SetChannel("wechat").SetConfig(map[string]any{"mch_id": "1234567890"}).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.PaymentOrder.UpdateOneID(order.ID).SetChannel("wechat").SetStatus("closed").SetClosedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	makeBill := func(amount string) []byte {
		return []byte("交易时间,商户号,微信订单号,商户订单号,交易状态,货币种类,应结订单金额,订单金额\n" +
			"`2026-12-10 10:00:00,`1234567890,`wx_revision,`" + order.GatewayOrderNo + ",`SUCCESS,`CNY,`" + amount + ",`" + amount + "\n" +
			wechatSuccessTotals + "`1,`" + amount + ",`0.00,`" + amount + "\n")
	}
	service := reconciliationsvc.New(client)
	if _, err := service.ImportWeChatBill(ctx, account.ID, "2026-12-10", makeBill("98.00")); err != nil {
		t.Fatalf("first ImportWeChatBill() error = %v", err)
	}
	first, err := client.PaymentDiscrepancy.Query().Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.PaymentDiscrepancy.UpdateOneID(first.ID).
		SetStatus("processing").SetClaimedBy(7).SetResolutionPath("refund").
		SetRefundNo("rf_bill_revision").SetChannelRefundNo("wx_rf_bill_revision").Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ImportWeChatBill(ctx, account.ID, "2026-12-10", makeBill("98.50")); err != nil {
		t.Fatalf("revised ImportWeChatBill() error = %v", err)
	}
	updated, err := client.PaymentDiscrepancy.Get(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ReportedAmount == nil || *updated.ReportedAmount != 9850 {
		t.Fatalf("revised reported amount = %v, want 9850", updated.ReportedAmount)
	}
	if updated.ProviderSnapshot["file_digest"] == first.ProviderSnapshot["file_digest"] {
		t.Fatalf("provider snapshot digest = %v, want revised file digest", updated.ProviderSnapshot["file_digest"])
	}
	if updated.Status != "processing" || updated.ClaimedBy == nil || *updated.ClaimedBy != 7 ||
		updated.ResolutionPath != "refund" || updated.RefundNo != "rf_bill_revision" || updated.ChannelRefundNo != "wx_rf_bill_revision" {
		t.Fatalf("review state changed during bill refresh: %#v", updated)
	}
}

func TestWeChatBillRejectsTotalsCountMismatch(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, _, order, account := seedPendingBoundOrder(t, "bill_totals_mismatch", now.Add(time.Hour))
	defer client.Close()
	ctx := t.Context()
	if _, err := client.ChannelAccount.UpdateOneID(account.ID).SetChannel("wechat").SetConfig(map[string]any{"mch_id": "1234567890"}).Save(ctx); err != nil {
		t.Fatal(err)
	}
	bill := []byte("交易时间,商户号,微信订单号,商户订单号,交易状态,货币种类,应结订单金额,订单金额\n" +
		"`2026-12-10 10:00:00,`1234567890,`wx_totals,`" + order.GatewayOrderNo + ",`SUCCESS,`CNY,`99.00,`99.00\n" +
		wechatSuccessTotals + "`2,`99.00,`0.00,`99.00\n")
	_, err := reconciliationsvc.New(client).ImportWeChatBill(ctx, account.ID, "2026-12-10", bill)
	if !errors.Is(err, reconciliationsvc.ErrInvalidWeChatBill) {
		t.Fatalf("ImportWeChatBill() error = %v, want invalid totals count", err)
	}
}

func TestWeChatBillRejectsMalformedTotals(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, _, order, account := seedPendingBoundOrder(t, "bill_totals_malformed", now.Add(time.Hour))
	defer client.Close()
	ctx := t.Context()
	if _, err := client.ChannelAccount.UpdateOneID(account.ID).SetChannel("wechat").SetConfig(map[string]any{"mch_id": "1234567890"}).Save(ctx); err != nil {
		t.Fatal(err)
	}
	bill := []byte("交易时间,商户号,微信订单号,商户订单号,交易状态,货币种类,应结订单金额,订单金额\n" +
		"`2026-12-10 10:00:00,`1234567890,`wx_totals_bad,`" + order.GatewayOrderNo + ",`SUCCESS,`CNY,`99.00,`99.00\n" +
		"总交易单数,应结订单总金额,手续费总金额,错误总额\n`1,`99.00,`0.00,`98.00\n")
	_, err := reconciliationsvc.New(client).ImportWeChatBill(ctx, account.ID, "2026-12-10", bill)
	if !errors.Is(err, reconciliationsvc.ErrInvalidWeChatBill) {
		t.Fatalf("ImportWeChatBill() error = %v, want invalid totals", err)
	}
}
