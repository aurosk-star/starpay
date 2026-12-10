package refundstest

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/mattn/go-sqlite3"

	"payment-gateway/ent"
	"payment-gateway/ent/enttest"
	appsvc "payment-gateway/internal/domain/apps/service"
	ordersvc "payment-gateway/internal/domain/orders/service"
	paymentsvc "payment-gateway/internal/domain/payments/service"
	refundrepo "payment-gateway/internal/domain/refunds/repository"
	refundsvc "payment-gateway/internal/domain/refunds/service"
	webhookrepo "payment-gateway/internal/domain/webhooks/repository"
	webhooksvc "payment-gateway/internal/domain/webhooks/service"
)

type fakeRefundGateway struct{ result *paymentsvc.RefundResult }

func (g *fakeRefundGateway) CreateRefund(ctx context.Context, input paymentsvc.CreateRefundInput) (*paymentsvc.RefundResult, error) {
	return g.result, nil
}

func (g *fakeRefundGateway) QueryRefund(ctx context.Context, input paymentsvc.QueryRefundInput) (*paymentsvc.RefundResult, error) {
	return g.result, nil
}

type refundGatewayProbe struct {
	createErr        error
	queryResult      *paymentsvc.RefundResult
	creates, queries int
}

func (g *refundGatewayProbe) CreateRefund(context.Context, paymentsvc.CreateRefundInput) (*paymentsvc.RefundResult, error) {
	g.creates++
	return g.queryResult, g.createErr
}

func (g *refundGatewayProbe) QueryRefund(context.Context, paymentsvc.QueryRefundInput) (*paymentsvc.RefundResult, error) {
	g.queries++
	return g.queryResult, nil
}

func TestRefundDeliveryFailureRollsBackAndRecoveryQueriesOriginal(t *testing.T) {
	for _, channel := range []string{"alipay", "paypal"} {
		t.Run(channel, func(t *testing.T) {
			testRefundDeliveryFailureRollsBack(t, channel)
		})
	}
}

func testRefundDeliveryFailureRollsBack(t *testing.T, channel string) {
	ctx := t.Context()
	db, err := sql.Open("sqlite3", "file:refund_outbox_rollback?mode=memory&cache=shared&_fk=1")
	if err != nil {
		t.Fatal(err)
	}
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	defer client.Close()
	if err := client.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}
	order := seedRefundableOrder(t, client, channel)
	if _, err := db.ExecContext(ctx, "CREATE TRIGGER deny_refund_delivery BEFORE INSERT ON webhook_deliveries BEGIN SELECT RAISE(FAIL, 'forced delivery failure'); END;"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	gateway := &refundGatewayProbe{queryResult: &paymentsvc.RefundResult{Status: "succeeded", ChannelRefundNo: "provider-refund", Amount: 500, Currency: "CNY"}}
	service := refundsvc.New(client, refundsvc.WithNow(func() time.Time { return now }), refundsvc.WithPaymentGateway(gateway), refundsvc.WithWebhookService(webhooksvc.New(client)))
	if _, _, err := service.Create(ctx, refundsvc.CreateInput{AppID: order.AppID, GatewayOrderNo: order.GatewayOrderNo, MerchantRefundNo: "refund", Amount: 500, Currency: "CNY"}); err == nil {
		t.Fatal("expected delivery failure")
	}
	item, err := client.Refund.Query().Only(ctx)
	if err != nil || item.Status != "pending" || item.SucceededAt != nil {
		t.Fatalf("refund after rollback = %#v, err=%v", item, err)
	}
	if channel == "paypal" && item.ChannelRefundNo != "provider-refund" {
		t.Fatal("PayPal refund reference must survive terminal transaction rollback")
	}
	count, err := client.WebhookEvent.Query().Count(ctx)
	if err != nil || count != 0 {
		t.Fatalf("events after rollback=%d err=%v", count, err)
	}
	if _, err := db.ExecContext(ctx, "DROP TRIGGER deny_refund_delivery"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(3 * time.Minute)
	item, err = service.Process(ctx, item.ID)
	if err != nil || item.Status != "succeeded" || gateway.creates != 1 || gateway.queries != 1 {
		t.Fatalf("recovery = %#v creates=%d queries=%d err=%v", item, gateway.creates, gateway.queries, err)
	}
	count, err = client.WebhookDelivery.Query().Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("deliveries after recovery=%d err=%v", count, err)
	}
}

func TestUnknownPayPalRefundNeverResends(t *testing.T) {
	ctx := t.Context()
	client := enttest.Open(t, dialect.SQLite, "file:unknown_paypal_refund?mode=memory&cache=shared&_fk=1")
	defer client.Close()
	order := seedRefundableOrder(t, client, "paypal")
	now := time.Now()
	gateway := &refundGatewayProbe{createErr: context.DeadlineExceeded}
	service := refundsvc.New(client, refundsvc.WithNow(func() time.Time { return now }), refundsvc.WithPaymentGateway(gateway))
	item, _, err := service.Create(ctx, refundsvc.CreateInput{AppID: order.AppID, GatewayOrderNo: order.GatewayOrderNo, MerchantRefundNo: "refund", Amount: 500, Currency: order.Currency})
	if err != nil || item.NextAttemptAt == nil {
		t.Fatalf("initial refund = %#v, err=%v", item, err)
	}
	now = now.Add(3 * time.Minute)
	item, err = service.Process(ctx, item.ID)
	if err != nil || item.Status != "pending" || item.NextAttemptAt != nil || gateway.creates != 1 || gateway.queries != 0 {
		t.Fatalf("uncertain refund = %#v creates=%d queries=%d err=%v", item, gateway.creates, gateway.queries, err)
	}
}

func seedRefundableOrder(t *testing.T, client *ent.Client, channel string) *ent.PaymentOrder {
	t.Helper()
	ctx := t.Context()
	if _, err := appsvc.New(client).CreateApp(ctx, appsvc.ManageAppInput{
		AppID: "recovery", Name: "Recovery", NotifyURL: "https://merchant.example.com/notify", Status: "enabled",
	}); err != nil {
		t.Fatal(err)
	}
	order, err := client.PaymentOrder.Create().SetAppID("recovery").SetMerchantOrderNo("order").SetGatewayOrderNo("gateway_order").
		SetSubject("Refundable order").SetStatus("paid").SetCurrency("CNY").SetAmount(1000).
		SetChannel(channel).SetChannelTradeNo("trade").SetChannelAccountID(1).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return order
}

func TestCreateRefundIsIdempotentAndPreventsOverRefund(t *testing.T) {
	client := enttest.Open(t, dialect.SQLite, "file:refund_service?mode=memory&cache=shared&_fk=1")
	defer client.Close()
	if _, err := appsvc.New(client).CreateApp(t.Context(), appsvc.ManageAppInput{AppID: "snsgo", Name: "SNSGO", Status: "enabled"}); err != nil {
		t.Fatalf("CreateApp() error = %v", err)
	}
	orderService := ordersvc.New(client)
	order, err := orderService.CreateOrder(t.Context(), ordersvc.ManageOrderInput{AppID: "snsgo", MerchantOrderNo: "biz_1", Subject: "Pro", Amount: 9900, Currency: "CNY", Channel: "alipay", PayMethod: "alipay"})
	if err != nil {
		t.Fatalf("CreateOrder() error = %v", err)
	}
	order, err = client.PaymentOrder.UpdateOneID(order.ID).SetStatus("paid").SetChannelAccountID(1).SetProviderOrderNo(order.GatewayOrderNo).SetChannelTradeNo("ali_trade_1").Save(t.Context())
	if err != nil {
		t.Fatalf("seed paid order error = %v", err)
	}
	gateway := &fakeRefundGateway{result: &paymentsvc.RefundResult{Channel: "alipay", ChannelAccountID: 1, RefundNo: "rf_provider", ChannelRefundNo: "rf_provider", Status: "succeeded", Amount: 6000, Currency: "CNY"}}
	service := refundsvc.New(client, refundsvc.WithPaymentGateway(gateway), refundsvc.WithWebhookService(webhooksvc.New(client)))
	input := refundsvc.CreateInput{AppID: "snsgo", GatewayOrderNo: order.GatewayOrderNo, MerchantRefundNo: "merchant_rf_1", Amount: 6000, Currency: "CNY", Reason: "duplicate", Metadata: map[string]any{"source": "test"}}
	first, created, err := service.Create(t.Context(), input)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if !created || first.Status != "succeeded" || first.Amount != 6000 {
		t.Fatalf("first=%#v created=%v, want succeeded refund", first, created)
	}
	events, total, err := webhookrepo.New(client).ListEvents(t.Context(), webhookrepo.ListEventsInput{EventType: webhooksvc.EventRefundSucceeded, ResourceType: webhooksvc.ResourceRefund})
	if err != nil || total != 1 || events[0].ResourceID != first.RefundNo {
		t.Fatalf("refund events=%#v total=%d err=%v, want one event for %s", events, total, err, first.RefundNo)
	}
	second, created, err := service.Create(t.Context(), input)
	if err != nil || created || second.ID != first.ID {
		t.Fatalf("idempotent refund=%#v created=%v err=%v, want existing %d", second, created, err, first.ID)
	}
	_, _, err = service.Create(t.Context(), refundsvc.CreateInput{AppID: "snsgo", GatewayOrderNo: order.GatewayOrderNo, MerchantRefundNo: "merchant_rf_2", Amount: 4000, Currency: "CNY"})
	if !errors.Is(err, refundsvc.ErrRefundAmountExceedsPaid) {
		t.Fatalf("over-refund error = %v, want ErrRefundAmountExceedsPaid", err)
	}
}

func TestRetryDoesNotReopenSucceededRefund(t *testing.T) {
	client := enttest.Open(t, dialect.SQLite, "file:refund_retry_succeeded?mode=memory&cache=shared&_fk=1")
	defer client.Close()
	if _, err := appsvc.New(client).CreateApp(t.Context(), appsvc.ManageAppInput{AppID: "retry_guard", Name: "Retry Guard", Status: "enabled"}); err != nil {
		t.Fatalf("CreateApp() error = %v", err)
	}
	orderService := ordersvc.New(client)
	order, err := orderService.CreateOrder(t.Context(), ordersvc.ManageOrderInput{AppID: "retry_guard", MerchantOrderNo: "merchant_order", Subject: "Item", Amount: 1000, Currency: "CNY", Channel: "alipay", PayMethod: "alipay"})
	if err != nil {
		t.Fatalf("CreateOrder() error = %v", err)
	}
	if _, err := client.PaymentOrder.UpdateOneID(order.ID).SetStatus("paid").SetChannelAccountID(1).SetChannelTradeNo("trade_1").Save(t.Context()); err != nil {
		t.Fatalf("mark order paid error = %v", err)
	}
	service := refundsvc.New(client, refundsvc.WithPaymentGateway(&fakeRefundGateway{result: &paymentsvc.RefundResult{Status: "succeeded", Amount: 500, Currency: "CNY"}}), refundsvc.WithWebhookService(webhooksvc.New(client)))
	created, _, err := service.Create(t.Context(), refundsvc.CreateInput{AppID: "retry_guard", GatewayOrderNo: order.GatewayOrderNo, MerchantRefundNo: "merchant_refund", Amount: 500, Currency: "CNY"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err := service.Retry(t.Context(), created.ID); !errors.Is(err, refundsvc.ErrRefundNotRetryable) {
		t.Fatalf("Retry() error = %v, want ErrRefundNotRetryable", err)
	}
	unchanged, err := client.Refund.Get(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("Refund.Get() error = %v", err)
	}
	if unchanged.Status != "succeeded" {
		t.Fatalf("refund status = %q, want succeeded", unchanged.Status)
	}
}

func TestLateProviderFailureCannotOverwriteSucceededRefund(t *testing.T) {
	client := enttest.Open(t, dialect.SQLite, "file:refund_late_failure?mode=memory&cache=shared&_fk=1")
	defer client.Close()
	if _, err := appsvc.New(client).CreateApp(t.Context(), appsvc.ManageAppInput{AppID: "late_result", Name: "Late result", Status: "enabled"}); err != nil {
		t.Fatalf("CreateApp() error = %v", err)
	}
	order, err := ordersvc.New(client).CreateOrder(t.Context(), ordersvc.ManageOrderInput{AppID: "late_result", MerchantOrderNo: "order_1", Subject: "Item", Amount: 1000, Currency: "CNY"})
	if err != nil {
		t.Fatalf("CreateOrder() error = %v", err)
	}
	created, err := client.Refund.Create().SetRefundNo("refund_1").SetAppID("late_result").SetPaymentOrderID(order.ID).SetGatewayOrderNo(order.GatewayOrderNo).SetMerchantOrderNo(order.MerchantOrderNo).SetMerchantRefundNo("merchant_refund_1").SetChannel("alipay").SetChannelAccountID(1).SetChannelTradeNo("trade_1").SetAmount(500).SetCurrency("CNY").SetStatus("succeeded").SetProviderSnapshot(map[string]any{}).SetSucceededAt(time.Now()).Save(t.Context())
	if err != nil {
		t.Fatalf("seed succeeded refund error = %v", err)
	}
	_, err = refundrepo.New(client, "sqlite").ApplyProviderResult(t.Context(), created.ID, refundrepo.ProviderResultInput{Status: "failed", FailureReason: "late provider failure", Snapshot: map[string]any{}, Now: time.Now()})
	if !errors.Is(err, refundrepo.ErrRefundStateChanged) {
		t.Fatalf("ApplyProviderResult() error = %v, want ErrRefundStateChanged", err)
	}
	persisted, err := client.Refund.Get(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("Refund.Get() error = %v", err)
	}
	if persisted.Status != "succeeded" || persisted.FailureReason != "" {
		t.Fatalf("refund = %#v, want succeeded without failure reason", persisted)
	}
}
