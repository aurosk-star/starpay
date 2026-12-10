package reconciliationstest

import (
	"testing"
	"time"

	reconciliationsvc "payment-gateway/internal/domain/reconciliations/service"
)

// Layouts from https://pay.wechatpay.cn/doc/v3/merchant/4013071246, with synthetic identifiers and amounts.
const (
	wechatSuccessHeader = "交易时间,公众账号ID,商户号,特约商户号,设备号,微信订单号,商户订单号,用户标识,交易类型,交易状态,付款银行,货币种类,应结订单金额,代金券金额,商品名称,商户数据包,手续费,费率,订单金额,费率备注\n"
	wechatAllHeader     = "交易时间,公众账号ID,商户号,特约商户号,设备号,微信订单号,商户订单号,用户标识,交易类型,交易状态,付款银行,货币种类,应结订单金额,代金券金额,微信退款单号,商户退款单号,退款金额,充值券退款金额,退款类型,退款状态,商品名称,商户数据包,手续费,费率,订单金额,申请退款金额,费率备注\n"
	wechatRefundHeader  = "交易时间,公众账号ID,商户号,特约商户号,设备号,微信订单号,商户订单号,用户标识,交易类型,交易状态,付款银行,货币种类,应结订单金额,代金券金额,退款申请时间,退款成功时间,微信退款单号,商户退款单号,退款金额,充值券退款金额,退款类型,退款状态,商品名称,商户数据包,手续费,费率,订单金额,申请退款金额,费率备注\n"
	wechatSuccessTotals = "总交易单数,应结订单总金额,手续费总金额,订单总金额\n"
	wechatFullTotals    = "总交易单数,应结订单总金额,退款总金额,充值券退款总金额,手续费总金额,订单总金额,申请退款总金额\n"
)

func TestWeChatBillAcceptsOfficialSuccessLayout(t *testing.T) {
	const details = "`2026-12-10 10:00:00,`wx_app,`1234567890,`0,`, `wx_trade,`gateway_order,`user,`JSAPI,`SUCCESS,`OTHERS,`CNY,`95.00,`0.00,`product,`, `0.00100,`0.60%,`99.00,`\n"
	for _, totals := range []string{
		wechatSuccessTotals + "`1,`95.00,`0.00,`99.00\n",
		wechatFullTotals + "`1.0,`95.00,`0.00,`0.00,`0.00,`99.00,`0.00\n",
	} {
		checkWeChatBillLayout(t, wechatSuccessHeader+details+totals, "bill_order_missing", "paid", 9900)
	}
}

func TestWeChatBillAcceptsOfficialAllAndRefundLayouts(t *testing.T) {
	const details = "`2026-12-10 23:59:50,`wx_app,`1234567890,`0,`, `wx_trade,`gateway_order,`user,`JSAPI,`REFUND,`OTHERS,`CNY,`0.00,`0.00,"
	const refund = "`wx_refund,`gateway_refund,`5.00,`0.00,`ORIGINAL,`SUCCESS,`product,`, `0.00000,`0.60%,`0.00,`6.00,`\n"
	const totals = wechatFullTotals + "`1,`0.00,`5.00,`0.00,`0.00,`0.00,`6.00\n"
	checkWeChatBillLayout(t, wechatAllHeader+details+refund+totals, "bill_refund_missing", "refunded", 600)
	checkWeChatBillLayout(t, wechatRefundHeader+details+"`2026-12-10 23:59:50,`2026-12-11 00:00:05,"+refund+totals, "bill_refund_missing", "refunded", 600)
}

func TestWeChatBillAcceptsPendingRefundAsUnconfirmedEvidence(t *testing.T) {
	const details = "`2026-12-10 23:59:50,`wx_app,`1234567890,`0,`, `wx_trade,`gateway_order,`user,`JSAPI,`REFUND,`OTHERS,`CNY,`0.00,`0.00,`2026-12-10 23:59:50,`,"
	const refund = "`wx_refund,`gateway_refund,`5.00,`0.00,`ORIGINAL,`PROCESSING,`product,`, `0.00000,`0.60%,`0.00,`6.00,`\n"
	const totals = wechatFullTotals + "`1,`0.00,`5.00,`0.00,`0.00,`0.00,`6.00\n"
	checkWeChatBillLayout(t, wechatRefundHeader+details+refund+totals, "bill_refund_unconfirmed", "processing", 600)
}

func checkWeChatBillLayout(t *testing.T, csv, kind, status string, amount int64) {
	t.Helper()
	client, _, _, account := seedPendingBoundOrder(t, t.Name(), time.Now().Add(time.Hour))
	defer client.Close()
	ctx := t.Context()
	if _, err := client.ChannelAccount.UpdateOneID(account.ID).SetChannel("wechat").SetConfig(map[string]any{"mch_id": "1234567890"}).Save(ctx); err != nil {
		t.Fatal(err)
	}
	imported, err := reconciliationsvc.New(client).ImportWeChatBill(ctx, account.ID, "2026-12-10", []byte(csv))
	if err != nil || imported.RowCount != 1 || imported.DiscrepancyCount != 1 {
		t.Fatalf("official WeChat bill = %#v err=%v", imported, err)
	}
	item, err := client.PaymentDiscrepancy.Query().Only(ctx)
	if err != nil || item.Kind != kind || item.ProviderStatus != status || item.ReportedAmount == nil || *item.ReportedAmount != amount {
		t.Fatalf("discrepancy = %#v err=%v, want %s %s %d", item, err, kind, status, amount)
	}
}
