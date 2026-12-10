package reconciliationstest

import (
	"context"
	"errors"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	_ "github.com/mattn/go-sqlite3"

	"payment-gateway/ent"
	"payment-gateway/ent/enttest"
	"payment-gateway/ent/paymentdiscrepancy"
	appsvc "payment-gateway/internal/domain/apps/service"
	channelrepo "payment-gateway/internal/domain/channels/repository"
	ordersvc "payment-gateway/internal/domain/orders/service"
	paymentsvc "payment-gateway/internal/domain/payments/service"
	reconciliationrepo "payment-gateway/internal/domain/reconciliations/repository"
	reconciliationsvc "payment-gateway/internal/domain/reconciliations/service"
	webhookrepo "payment-gateway/internal/domain/webhooks/repository"
	webhooksvc "payment-gateway/internal/domain/webhooks/service"
)

type fakePaymentGateway struct {
	result     *paymentsvc.NotifyResult
	err        error
	closeCalls int
	query      func(context.Context, paymentsvc.QueryPaymentInput) (*paymentsvc.NotifyResult, error)
}

type fakeReconciliationEnqueuer struct {
	ids []int
	err error
}

func (e *fakeReconciliationEnqueuer) EnqueuePaymentReconciliation(_ context.Context, id int) error {
	e.ids = append(e.ids, id)
	return e.err
}

func TestRequestForOrderEnqueuesImmediateReconciliation(t *testing.T) {
	now := time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)
	client, orderService, order, _ := seedPendingBoundOrder(t, "reconciliation_request", now.Add(time.Hour))
	defer client.Close()
	enqueuer := &fakeReconciliationEnqueuer{}
	service := reconciliationsvc.New(client,
		reconciliationsvc.WithOrderService(orderService),
		reconciliationsvc.WithNow(func() time.Time { return now }),
		reconciliationsvc.WithEnqueuer(enqueuer),
	)

	item, err := service.RequestForOrder(t.Context(), order)
	if err != nil {
		t.Fatalf("RequestForOrder() error = %v", err)
	}
	if item == nil || item.Status != "pending" || item.NextAttemptAt == nil || item.NextAttemptAt.After(now) {
		t.Fatalf("item = %#v, want pending item due immediately", item)
	}
	if len(enqueuer.ids) != 1 || enqueuer.ids[0] != item.ID {
		t.Fatalf("enqueued ids = %#v, want [%d]", enqueuer.ids, item.ID)
	}
	item, err = service.RequestForOrder(t.Context(), order)
	if err != nil {
		t.Fatalf("second RequestForOrder() error = %v", err)
	}
	if item.AttemptCount != 0 || len(enqueuer.ids) != 1 {
		t.Fatalf("second request item=%#v enqueued=%#v, want unchanged item and one enqueue", item, enqueuer.ids)
	}
}

func TestRequestForOrderPreservesAttemptCount(t *testing.T) {
	now := time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)
	client, orderService, order, _ := seedPendingBoundOrder(t, "reconciliation_request_attempts", now.Add(time.Hour))
	defer client.Close()
	enqueuer := &fakeReconciliationEnqueuer{}
	service := reconciliationsvc.New(client,
		reconciliationsvc.WithOrderService(orderService),
		reconciliationsvc.WithNow(func() time.Time { return now }),
		reconciliationsvc.WithEnqueuer(enqueuer),
	)
	item, err := service.EnsureForOrder(t.Context(), order)
	if err != nil {
		t.Fatalf("EnsureForOrder() error = %v", err)
	}
	item, err = client.PaymentReconciliation.UpdateOneID(item.ID).SetAttemptCount(3).Save(t.Context())
	if err != nil {
		t.Fatalf("set attempt count error = %v", err)
	}
	requested, err := service.RequestForOrder(t.Context(), order)
	if err != nil {
		t.Fatalf("RequestForOrder() error = %v", err)
	}
	if requested.AttemptCount != 3 {
		t.Fatalf("attempt count = %d, want 3", requested.AttemptCount)
	}
}

func TestRequestForOrderDoesNotBypassRetryBackoff(t *testing.T) {
	now := time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)
	client, orderService, order, account := seedPendingBoundOrder(t, "reconciliation_request_backoff", now.Add(time.Hour))
	defer client.Close()
	enqueuer := &fakeReconciliationEnqueuer{}
	gateway := &fakePaymentGateway{result: &paymentsvc.NotifyResult{
		Channel: "alipay", ChannelAccountID: account.ID, GatewayOrderNo: order.GatewayOrderNo,
		Status: "pending", Amount: order.Amount, Currency: order.Currency,
	}}
	service := reconciliationsvc.New(client,
		reconciliationsvc.WithOrderService(orderService),
		reconciliationsvc.WithPaymentGateway(gateway),
		reconciliationsvc.WithNow(func() time.Time { return now }),
		reconciliationsvc.WithEnqueuer(enqueuer),
	)
	item, err := service.RequestForOrder(t.Context(), order)
	if err != nil {
		t.Fatalf("first RequestForOrder() error = %v", err)
	}
	if _, err := service.Process(t.Context(), item.ID); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	item, err = service.RequestForOrder(t.Context(), order)
	if err != nil {
		t.Fatalf("second RequestForOrder() error = %v", err)
	}
	if item.AttemptCount != 1 || len(enqueuer.ids) != 1 {
		t.Fatalf("item=%#v enqueued=%#v, want preserved backoff and one enqueue", item, enqueuer.ids)
	}
}

func TestRequestForOrderEnqueuesAlreadyDueReconciliation(t *testing.T) {
	now := time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)
	client, orderService, order, _ := seedPendingBoundOrder(t, "reconciliation_request_due", now.Add(time.Hour))
	defer client.Close()
	enqueuer := &fakeReconciliationEnqueuer{}
	service := reconciliationsvc.New(client,
		reconciliationsvc.WithOrderService(orderService),
		reconciliationsvc.WithNow(func() time.Time { return now }),
		reconciliationsvc.WithEnqueuer(enqueuer),
	)
	item, err := service.EnsureForOrder(t.Context(), order)
	if err != nil {
		t.Fatalf("EnsureForOrder() error = %v", err)
	}
	if _, err := client.PaymentReconciliation.UpdateOneID(item.ID).SetNextAttemptAt(now.Add(-time.Minute)).Save(t.Context()); err != nil {
		t.Fatalf("set due time error = %v", err)
	}
	item, err = service.RequestForOrder(t.Context(), order)
	if err != nil {
		t.Fatalf("RequestForOrder() error = %v", err)
	}
	if len(enqueuer.ids) != 1 || enqueuer.ids[0] != item.ID {
		t.Fatalf("enqueued ids = %#v, want [%d]", enqueuer.ids, item.ID)
	}
}

func TestRequestForOrderRetriesEnqueueFailure(t *testing.T) {
	now := time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)
	client, orderService, order, _ := seedPendingBoundOrder(t, "reconciliation_request_enqueue_retry", now.Add(time.Hour))
	defer client.Close()
	enqueuer := &fakeReconciliationEnqueuer{err: context.DeadlineExceeded}
	service := reconciliationsvc.New(client,
		reconciliationsvc.WithOrderService(orderService),
		reconciliationsvc.WithNow(func() time.Time { return now }),
		reconciliationsvc.WithEnqueuer(enqueuer),
	)
	if _, err := service.RequestForOrder(t.Context(), order); err == nil {
		t.Fatal("first RequestForOrder() error = nil, want enqueue error")
	}
	enqueuer.err = nil
	if _, err := service.RequestForOrder(t.Context(), order); err != nil {
		t.Fatalf("second RequestForOrder() error = %v", err)
	}
	if len(enqueuer.ids) != 2 {
		t.Fatalf("enqueue calls = %#v, want two attempts", enqueuer.ids)
	}
}

func TestRequestForOrderSkipsTerminalOrder(t *testing.T) {
	now := time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)
	client, orderService, order, _ := seedPendingBoundOrder(t, "reconciliation_request_terminal", now.Add(time.Hour))
	defer client.Close()
	order, err := orderService.MarkPaid(t.Context(), order.ID, "trade_terminal")
	if err != nil {
		t.Fatalf("MarkPaid() error = %v", err)
	}
	enqueuer := &fakeReconciliationEnqueuer{}
	service := reconciliationsvc.New(client,
		reconciliationsvc.WithOrderService(orderService),
		reconciliationsvc.WithNow(func() time.Time { return now }),
		reconciliationsvc.WithEnqueuer(enqueuer),
	)
	item, err := service.RequestForOrder(t.Context(), order)
	if err != nil {
		t.Fatalf("RequestForOrder() error = %v", err)
	}
	if item != nil || len(enqueuer.ids) != 0 {
		t.Fatalf("item=%#v enqueued=%#v, want no-op", item, enqueuer.ids)
	}
}

func (g *fakePaymentGateway) QueryPayment(ctx context.Context, input paymentsvc.QueryPaymentInput) (*paymentsvc.NotifyResult, error) {
	if g.query != nil {
		return g.query(ctx, input)
	}
	return g.result, g.err
}

func (g *fakePaymentGateway) ClosePayment(ctx context.Context, input paymentsvc.ClosePaymentInput) error {
	g.closeCalls++
	return g.err
}

func TestProcessMarksVerifiedPaidOrderAndResolvesReconciliation(t *testing.T) {
	ctx := context.Background()
	client := enttest.Open(t, dialect.SQLite, "file:reconciliation_paid?mode=memory&cache=shared&_fk=1")
	defer client.Close()

	if _, err := appsvc.New(client).CreateApp(ctx, appsvc.ManageAppInput{AppID: "snsgo", Name: "SNSGO", Status: "enabled", NotifyURL: "https://merchant.example.com/webhooks"}); err != nil {
		t.Fatalf("CreateApp() error = %v", err)
	}
	account, err := channelrepo.New(client).Create(ctx, channelrepo.CreateChannelAccountInput{Channel: "alipay", Name: "Alipay", Enabled: true, Env: "sandbox", Config: map[string]any{"app_id": "app"}})
	if err != nil {
		t.Fatalf("Create channel account error = %v", err)
	}
	orderService := ordersvc.New(client, ordersvc.WithWebhookService(webhooksvc.New(client)))
	order, err := orderService.CreateOrder(ctx, ordersvc.ManageOrderInput{AppID: "snsgo", MerchantOrderNo: "biz_1", Subject: "Pro", Amount: 9900, Currency: "CNY", Channel: "alipay", PayMethod: "alipay"})
	if err != nil {
		t.Fatalf("CreateOrder() error = %v", err)
	}
	order, err = client.PaymentOrder.UpdateOneID(order.ID).SetChannelAccountID(account.ID).SetProviderOrderNo(order.GatewayOrderNo).Save(ctx)
	if err != nil {
		t.Fatalf("bind order error = %v", err)
	}
	now := time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)
	gateway := &fakePaymentGateway{result: &paymentsvc.NotifyResult{Channel: "alipay", ChannelAccountID: account.ID, GatewayOrderNo: order.GatewayOrderNo, ChannelTradeNo: "ali_trade_1", Status: "paid", Amount: 9900, Currency: "CNY"}}
	service := reconciliationsvc.New(client, reconciliationsvc.WithPaymentGateway(gateway), reconciliationsvc.WithOrderService(orderService), reconciliationsvc.WithNow(func() time.Time { return now }))
	reconciliation, err := service.EnsureForOrder(ctx, order)
	if err != nil {
		t.Fatalf("EnsureForOrder() error = %v", err)
	}
	processed, err := service.Process(ctx, reconciliation.ID)
	if err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if processed.Status != "resolved" || processed.LastProviderStatus != "paid" || processed.ResolvedAt == nil {
		t.Fatalf("reconciliation = %#v, want resolved paid", processed)
	}
	persisted, err := client.PaymentOrder.Get(ctx, order.ID)
	if err != nil {
		t.Fatalf("Get order error = %v", err)
	}
	if persisted.Status != "paid" || persisted.ChannelTradeNo != "ali_trade_1" {
		t.Fatalf("order = %#v, want paid", persisted)
	}
	_, total, err := webhookrepo.New(client).ListEvents(ctx, webhookrepo.ListEventsInput{EventType: webhooksvc.EventPaymentSucceeded})
	if err != nil || total != 1 {
		t.Fatalf("payment succeeded events total=%d err=%v, want 1", total, err)
	}
}

func TestProcessClosesExpiredProviderPendingOrder(t *testing.T) {
	now := time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)
	client, orderService, order, account := seedPendingBoundOrder(t, "reconciliation_expired", now.Add(-time.Minute))
	defer client.Close()
	gateway := &fakePaymentGateway{result: &paymentsvc.NotifyResult{Channel: "alipay", ChannelAccountID: account.ID, GatewayOrderNo: order.GatewayOrderNo, Status: "pending", Amount: order.Amount, Currency: order.Currency}}
	service := reconciliationsvc.New(client, reconciliationsvc.WithPaymentGateway(gateway), reconciliationsvc.WithOrderService(orderService), reconciliationsvc.WithNow(func() time.Time { return now }))
	item, err := service.EnsureForOrder(t.Context(), order)
	if err != nil {
		t.Fatalf("EnsureForOrder() error = %v", err)
	}
	processed, err := service.Process(t.Context(), item.ID)
	if err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if processed.Status != "resolved" || processed.LastProviderStatus != "closed" || gateway.closeCalls != 1 {
		t.Fatalf("reconciliation=%#v closeCalls=%d, want resolved close", processed, gateway.closeCalls)
	}
	persisted, _ := client.PaymentOrder.Get(t.Context(), order.ID)
	if persisted.Status != "closed" {
		t.Fatalf("order status = %q, want closed", persisted.Status)
	}
}

func TestEnsureCloseCheckKeepsLegacyUnboundClosedOrderAuditable(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, orderService, order, _ := seedPendingBoundOrder(t, "close_check_legacy", now.Add(time.Hour))
	defer client.Close()
	order, err := client.PaymentOrder.UpdateOneID(order.ID).
		ClearChannelAccountID().
		ClearProviderOrderNo().
		SetStatus("closed").
		SetClosedAt(now).
		Save(t.Context())
	if err != nil {
		t.Fatalf("make legacy closed order: %v", err)
	}

	service := reconciliationsvc.New(client,
		reconciliationsvc.WithOrderService(orderService),
		reconciliationsvc.WithNow(func() time.Time { return now }),
	)
	check, err := service.EnsureCloseCheck(t.Context(), order, "admin")
	if err != nil {
		t.Fatalf("EnsureCloseCheck() error = %v", err)
	}
	if check.Status != "pending" || check.ChannelAccountID != nil || check.NextAttemptAt == nil {
		t.Fatalf("close check = %#v, want pending and auditable without provider account", check)
	}
	if want := now.Add(5 * time.Minute); !check.NextAttemptAt.Equal(want) {
		t.Fatalf("next attempt = %s, want %s", check.NextAttemptAt, want)
	}

	check, err = service.EnsureCloseCheck(t.Context(), order, "merchant")
	if err != nil {
		t.Fatalf("repeat EnsureCloseCheck() error = %v", err)
	}
	if check.ID == 0 || check.CloseSource != "admin" {
		t.Fatalf("repeated close check = %#v, want same original check", check)
	}
}

func TestProcessCloseCheckRecordsProviderPaidDiscrepancyWithoutChangingClosedOrder(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, orderService, order, account := seedPendingBoundOrder(t, "close_check_paid", now.Add(time.Hour))
	defer client.Close()
	order, err := client.PaymentOrder.UpdateOneID(order.ID).SetStatus("closed").SetClosedAt(now).Save(t.Context())
	if err != nil {
		t.Fatalf("close order: %v", err)
	}
	gateway := &fakePaymentGateway{result: &paymentsvc.NotifyResult{
		Channel: "alipay", ChannelAccountID: account.ID, GatewayOrderNo: order.GatewayOrderNo,
		ChannelTradeNo: "ali_trade_after_close", Status: "paid", Amount: order.Amount, Currency: order.Currency,
	}}
	service := reconciliationsvc.New(client,
		reconciliationsvc.WithPaymentGateway(gateway),
		reconciliationsvc.WithOrderService(orderService),
		reconciliationsvc.WithNow(func() time.Time { return now.Add(5 * time.Minute) }),
	)
	check, err := service.EnsureCloseCheck(t.Context(), order, "admin")
	if err != nil {
		t.Fatalf("EnsureCloseCheck() error = %v", err)
	}
	check, err = service.ProcessCloseCheck(t.Context(), check.ID)
	if err != nil {
		t.Fatalf("ProcessCloseCheck() error = %v", err)
	}
	if check.Status != "resolved" || check.LastProviderStatus != "paid" {
		t.Fatalf("close check = %#v, want resolved with paid provider status", check)
	}
	discrepancies, err := client.PaymentDiscrepancy.Query().All(t.Context())
	if err != nil {
		t.Fatalf("list discrepancies: %v", err)
	}
	if len(discrepancies) != 1 || discrepancies[0].Kind != "closed_but_paid" || discrepancies[0].Source != "query" {
		t.Fatalf("discrepancies = %#v, want one closed_but_paid observation", discrepancies)
	}
	persisted, err := client.PaymentOrder.Get(t.Context(), order.ID)
	if err != nil {
		t.Fatalf("reload order: %v", err)
	}
	if persisted.Status != "closed" {
		t.Fatalf("order status = %q, want financial correction deferred to review", persisted.Status)
	}
}

func TestProcessCloseCheckRejectsUnmatchedProviderPayment(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, orderService, order, account := seedPendingBoundOrder(t, "close_check_mismatch", now.Add(time.Hour))
	defer client.Close()
	order, err := client.PaymentOrder.UpdateOneID(order.ID).SetStatus("closed").SetClosedAt(now).Save(t.Context())
	if err != nil {
		t.Fatalf("close order: %v", err)
	}
	gateway := &fakePaymentGateway{result: &paymentsvc.NotifyResult{
		Channel: "alipay", ChannelAccountID: account.ID, GatewayOrderNo: "other_gateway_order",
		ChannelTradeNo: "ali_trade_wrong_order", Status: "paid", Amount: order.Amount, Currency: order.Currency,
	}}
	service := reconciliationsvc.New(client,
		reconciliationsvc.WithPaymentGateway(gateway),
		reconciliationsvc.WithOrderService(orderService),
		reconciliationsvc.WithNow(func() time.Time { return now.Add(5 * time.Minute) }),
	)
	check, err := service.EnsureCloseCheck(t.Context(), order, "admin")
	if err != nil {
		t.Fatalf("EnsureCloseCheck() error = %v", err)
	}
	check, err = service.ProcessCloseCheck(t.Context(), check.ID)
	if err != nil {
		t.Fatalf("ProcessCloseCheck() error = %v", err)
	}
	if check.Status != "manual_required" || check.LastError == "" {
		t.Fatalf("close check = %#v, want manual_required with mismatch evidence", check)
	}
	count, err := client.PaymentDiscrepancy.Query().Where(paymentdiscrepancy.Kind("closed_payment_unverified")).Count(t.Context())
	if err != nil {
		t.Fatalf("count discrepancies: %v", err)
	}
	if count != 1 {
		t.Fatalf("discrepancy count = %d, want one unmatched payment requiring review", count)
	}
}

func TestRecordClosedPaymentDiscrepancyIsIdempotentByProviderTrade(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, orderService, order, account := seedPendingBoundOrder(t, "close_check_duplicate_trade", now.Add(time.Hour))
	defer client.Close()
	order, err := client.PaymentOrder.UpdateOneID(order.ID).SetStatus("closed").SetClosedAt(now).Save(t.Context())
	if err != nil {
		t.Fatalf("close order: %v", err)
	}
	service := reconciliationsvc.New(client,
		reconciliationsvc.WithOrderService(orderService),
		reconciliationsvc.WithNow(func() time.Time { return now }),
	)
	observation := reconciliationsvc.ClosedPaymentObservation{
		Channel: "alipay", ChannelAccountID: account.ID, GatewayOrderNo: order.GatewayOrderNo,
		ChannelTradeNo: "ali_trade_once", Status: "paid", Amount: order.Amount,
		Currency: order.Currency, Source: "query", Snapshot: map[string]any{"trade_no": "ali_trade_once"},
	}
	first, err := service.RecordClosedPaymentDiscrepancy(t.Context(), order, observation)
	if err != nil {
		t.Fatalf("first RecordClosedPaymentDiscrepancy() error = %v", err)
	}
	second, err := service.RecordClosedPaymentDiscrepancy(t.Context(), order, observation)
	if err != nil {
		t.Fatalf("second RecordClosedPaymentDiscrepancy() error = %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("first discrepancy id=%d second=%d, want same deduplicated record", first.ID, second.ID)
	}
	count, err := client.PaymentDiscrepancy.Query().Count(t.Context())
	if err != nil || count != 1 {
		t.Fatalf("discrepancy count=%d err=%v, want one", count, err)
	}
}

func TestRecordClosedPaymentDiscrepancyRejectsAmountMismatch(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, orderService, order, account := seedPendingBoundOrder(t, "close_check_amount_mismatch", now.Add(time.Hour))
	defer client.Close()
	order, err := client.PaymentOrder.UpdateOneID(order.ID).SetStatus("closed").SetClosedAt(now).Save(t.Context())
	if err != nil {
		t.Fatalf("close order: %v", err)
	}
	service := reconciliationsvc.New(client, reconciliationsvc.WithOrderService(orderService))
	_, err = service.RecordClosedPaymentDiscrepancy(t.Context(), order, reconciliationsvc.ClosedPaymentObservation{
		Channel: "alipay", ChannelAccountID: account.ID, GatewayOrderNo: order.GatewayOrderNo,
		ChannelTradeNo: "ali_trade_wrong_amount", Status: "paid", Amount: order.Amount + 1,
		Currency: order.Currency, Source: "notify",
	})
	if !errors.Is(err, reconciliationsvc.ErrClosedPaymentNotVerified) {
		t.Fatalf("RecordClosedPaymentDiscrepancy() error = %v, want ErrClosedPaymentNotVerified", err)
	}
	count, err := client.PaymentDiscrepancy.Query().Where(paymentdiscrepancy.Kind("closed_payment_unverified")).Count(t.Context())
	if err != nil || count != 1 {
		t.Fatalf("discrepancy count=%d err=%v, want quarantined observation", count, err)
	}
}

func TestScanDueCloseChecksRecoversStaleWorkerClaim(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, orderService, order, _ := seedPendingBoundOrder(t, "close_check_stale", now.Add(time.Hour))
	defer client.Close()
	order, err := client.PaymentOrder.UpdateOneID(order.ID).SetStatus("closed").SetClosedAt(now.Add(-time.Hour)).Save(t.Context())
	if err != nil {
		t.Fatalf("close order: %v", err)
	}
	enqueuer := &fakeCloseCheckEnqueuer{}
	service := reconciliationsvc.New(client,
		reconciliationsvc.WithOrderService(orderService),
		reconciliationsvc.WithNow(func() time.Time { return now }),
		reconciliationsvc.WithCloseCheckEnqueuer(enqueuer),
	)
	check, err := service.EnsureCloseCheck(t.Context(), order, "admin")
	if err != nil {
		t.Fatalf("EnsureCloseCheck() error = %v", err)
	}
	if _, err := client.PaymentCloseCheck.UpdateOneID(check.ID).SetStatus("processing").SetLastAttemptAt(now.Add(-6 * time.Minute)).Save(t.Context()); err != nil {
		t.Fatalf("mark stale processing: %v", err)
	}
	count, err := service.ScanDueCloseChecks(t.Context(), 10)
	if err != nil || count != 1 {
		t.Fatalf("ScanDueCloseChecks() count=%d error=%v, want one recovered check", count, err)
	}
	if len(enqueuer.ids) != 1 || enqueuer.ids[0] != check.ID {
		t.Fatalf("enqueued ids=%v, want [%d]", enqueuer.ids, check.ID)
	}
}

func TestScanDueCloseChecksDiscoversClosedLegacyOrdersWithoutStarvation(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, orderService, first, _ := seedPendingBoundOrder(t, "close_check_history_first", now.Add(time.Hour))
	defer client.Close()
	second, err := orderService.CreateOrder(t.Context(), ordersvc.ManageOrderInput{AppID: first.AppID, MerchantOrderNo: "history_second", Subject: "Second", Amount: 9900, Currency: "CNY", Channel: "alipay", PayMethod: "alipay", ExpiresAt: ptrTime(now.Add(time.Hour))})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}
	if _, err := client.PaymentOrder.UpdateOneID(second.ID).SetStatus("closed").SetClosedAt(now.Add(-2 * time.Hour)).Save(t.Context()); err != nil {
		t.Fatalf("close second: %v", err)
	}
	if _, err := client.PaymentOrder.UpdateOneID(first.ID).SetStatus("closed").SetClosedAt(now.Add(-time.Hour)).Save(t.Context()); err != nil {
		t.Fatalf("close first: %v", err)
	}
	service := reconciliationsvc.New(client,
		reconciliationsvc.WithOrderService(orderService),
		reconciliationsvc.WithNow(func() time.Time { return now }),
	)
	if _, err := service.ScanDueCloseChecks(t.Context(), 1); err != nil {
		t.Fatalf("first scan: %v", err)
	}
	if _, err := service.ScanDueCloseChecks(t.Context(), 1); err != nil {
		t.Fatalf("second scan: %v", err)
	}
	checks, err := client.PaymentCloseCheck.Query().All(t.Context())
	if err != nil || len(checks) != 2 {
		t.Fatalf("close checks=%d err=%v, want both legacy orders despite page size one", len(checks), err)
	}
	for _, check := range checks {
		if check.Status != "manual_required" || check.CloseSource != "historical" {
			t.Fatalf("close check = %#v, want visible legacy item requiring manual review", check)
		}
	}
}

type fakeCloseCheckEnqueuer struct {
	ids []int
	err error
}

func ptrTime(value time.Time) *time.Time { return &value }

func (e *fakeCloseCheckEnqueuer) EnqueuePaymentCloseCheck(_ context.Context, id int) error {
	e.ids = append(e.ids, id)
	return e.err
}

func TestProcessMovesToManualRequiredAfterEighthFailure(t *testing.T) {
	now := time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)
	client, orderService, order, _ := seedPendingBoundOrder(t, "reconciliation_manual", now.Add(time.Hour))
	defer client.Close()
	gateway := &fakePaymentGateway{err: context.DeadlineExceeded}
	service := reconciliationsvc.New(client, reconciliationsvc.WithPaymentGateway(gateway), reconciliationsvc.WithOrderService(orderService), reconciliationsvc.WithNow(func() time.Time { return now }))
	item, err := service.EnsureForOrder(t.Context(), order)
	if err != nil {
		t.Fatalf("EnsureForOrder() error = %v", err)
	}
	if _, err := client.PaymentReconciliation.UpdateOneID(item.ID).SetAttemptCount(7).SetStatus("pending").Save(t.Context()); err != nil {
		t.Fatalf("seed attempt count error = %v", err)
	}
	processed, err := service.Process(t.Context(), item.ID)
	if err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if processed.Status != "manual_required" || processed.AttemptCount != 8 || processed.NextAttemptAt != nil || processed.LastError == "" {
		t.Fatalf("reconciliation = %#v, want manual_required after 8 attempts", processed)
	}
}

func TestStaleReconciliationWorkerCannotCompleteReclaimedAttempt(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	client, orderService, order, _ := seedPendingBoundOrder(t, "reconciliation_stale_worker", now.Add(time.Hour))
	defer client.Close()
	var service reconciliationsvc.Service
	var reconciliationID int
	queryCalls := 0
	gateway := &fakePaymentGateway{query: func(ctx context.Context, _ paymentsvc.QueryPaymentInput) (*paymentsvc.NotifyResult, error) {
		queryCalls++
		if queryCalls == 1 {
			now = now.Add(6 * time.Minute)
			if _, err := reconciliationrepo.New(client).RecoverStale(ctx, now.Add(-5*time.Minute)); err != nil {
				return nil, err
			}
			if _, err := service.Process(ctx, reconciliationID); err != nil {
				return nil, err
			}
			return &paymentsvc.NotifyResult{Status: "pending", Raw: map[string]any{"worker": "stale"}}, nil
		}
		return &paymentsvc.NotifyResult{Status: "pending", Raw: map[string]any{"worker": "current"}}, nil
	}}
	service = reconciliationsvc.New(client, reconciliationsvc.WithPaymentGateway(gateway), reconciliationsvc.WithOrderService(orderService), reconciliationsvc.WithNow(func() time.Time { return now }))
	item, err := service.EnsureForOrder(t.Context(), order)
	if err != nil {
		t.Fatalf("EnsureForOrder() error = %v", err)
	}
	reconciliationID = item.ID
	_, err = service.Process(t.Context(), item.ID)
	if err == nil {
		t.Fatal("stale Process() error = nil, want claim conflict")
	}
	current, err := client.PaymentReconciliation.Get(t.Context(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != "pending" || current.ProviderSnapshot["worker"] != "current" {
		t.Fatalf("reconciliation after stale completion = %#v, want current worker's result", current)
	}
}

func seedPendingBoundOrder(t *testing.T, databaseName string, expiresAt time.Time) (*ent.Client, ordersvc.Service, *ent.PaymentOrder, *ent.ChannelAccount) {
	t.Helper()
	ctx := context.Background()
	client := enttest.Open(t, dialect.SQLite, "file:"+databaseName+"?mode=memory&cache=shared&_fk=1")
	if _, err := appsvc.New(client).CreateApp(ctx, appsvc.ManageAppInput{AppID: databaseName, Name: databaseName, Status: "enabled", NotifyURL: "https://merchant.example.com/webhooks"}); err != nil {
		t.Fatalf("CreateApp() error = %v", err)
	}
	account, err := channelrepo.New(client).Create(ctx, channelrepo.CreateChannelAccountInput{Channel: "alipay", Name: "Alipay", Enabled: true, Env: "sandbox", Config: map[string]any{"app_id": "app"}})
	if err != nil {
		t.Fatalf("Create channel account error = %v", err)
	}
	orderService := ordersvc.New(client, ordersvc.WithWebhookService(webhooksvc.New(client)))
	order, err := orderService.CreateOrder(ctx, ordersvc.ManageOrderInput{AppID: databaseName, MerchantOrderNo: "biz_" + databaseName, Subject: "Pro", Amount: 9900, Currency: "CNY", Channel: "alipay", PayMethod: "alipay", ExpiresAt: &expiresAt})
	if err != nil {
		t.Fatalf("CreateOrder() error = %v", err)
	}
	order, err = client.PaymentOrder.UpdateOneID(order.ID).SetChannelAccountID(account.ID).SetProviderOrderNo(order.GatewayOrderNo).Save(ctx)
	if err != nil {
		t.Fatalf("bind order error = %v", err)
	}
	return client, orderService, order, account
}
