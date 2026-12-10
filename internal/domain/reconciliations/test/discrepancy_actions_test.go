package reconciliationstest

import (
	"context"
	"errors"
	"testing"
	"time"

	"payment-gateway/ent"
	"payment-gateway/ent/webhookevent"
	paymentsvc "payment-gateway/internal/domain/payments/service"
	reconciliationsvc "payment-gateway/internal/domain/reconciliations/service"
	webhooksvc "payment-gateway/internal/domain/webhooks/service"
)

type recoveryGateway struct {
	fakePaymentGateway
	refundResult *paymentsvc.RefundResult
}

func (g *recoveryGateway) QueryRefund(context.Context, paymentsvc.QueryRefundInput) (*paymentsvc.RefundResult, error) {
	return g.refundResult, nil
}

func TestClaimAndVerifyDiscrepancyRefund(t *testing.T) {
	client, svc, item, gateway, order := seedDiscrepancy(t, "discrepancy_refund")
	claim := reconciliationsvc.DiscrepancyActionInput{OperationID: "claim", Version: item.Version, Action: "claim_refund", Reason: "merchant declined fulfillment", MerchantConfirmation: true}
	claimed, action, err := svc.ApplyDiscrepancyAction(t.Context(), item.ID, 7, claim)
	if err != nil || claimed.Status != "processing" || claimed.ResolutionPath != "refund" || *claimed.ClaimedBy != 7 || action.FromVersion != item.Version {
		t.Fatalf("claim: item=%v action=%v err=%v", claimed, action, err)
	}
	_, repeated, err := svc.ApplyDiscrepancyAction(t.Context(), item.ID, 7, claim)
	if err != nil || repeated.ID != action.ID {
		t.Fatalf("claim replay: action=%v err=%v", repeated, err)
	}
	_, _, err = svc.ApplyDiscrepancyAction(t.Context(), item.ID, 8, claim)
	if !errors.Is(err, reconciliationsvc.ErrDiscrepancyConflict) {
		t.Fatalf("other operator reused operation ID: %v", err)
	}
	confirm := reconciliationsvc.DiscrepancyActionInput{OperationID: "fulfill", Version: claimed.Version, Action: "confirm_fulfillment", Reason: "try conflicting resolution", MerchantConfirmation: true}
	_, _, err = svc.ApplyDiscrepancyAction(t.Context(), item.ID, 8, confirm)
	if !errors.Is(err, reconciliationsvc.ErrDiscrepancyConflict) {
		t.Fatalf("conflicting resolution: %v", err)
	}
	resolve := reconciliationsvc.DiscrepancyActionInput{OperationID: "resolve", Version: claimed.Version, Action: "resolve_refund", Reason: "merchant confirmed refund recording", MerchantConfirmation: true, RefundNo: "refund-1", RefundAmount: order.Amount, RefundCurrency: order.Currency}
	gateway.refundResult = &paymentsvc.RefundResult{
		Status: "succeeded", RefundNo: "refund-1", ChannelRefundNo: "external-1", Channel: order.Channel,
		ChannelAccountID: order.ChannelAccountID, Amount: order.Amount, Currency: order.Currency,
		Raw: map[string]any{"out_trade_no": order.GatewayOrderNo, "trade_no": "wrong-trade"},
	}
	_, _, err = svc.ApplyDiscrepancyAction(t.Context(), item.ID, 7, resolve)
	if !errors.Is(err, reconciliationsvc.ErrDiscrepancyEvidenceRequired) {
		t.Fatalf("different captured trade: %v", err)
	}
	gateway.refundResult.Raw["trade_no"] = *item.ChannelTradeNo
	resolve.MerchantConfirmation = false
	if _, _, err := svc.ApplyDiscrepancyAction(t.Context(), item.ID, 7, resolve); !errors.Is(err, reconciliationsvc.ErrDiscrepancyConfirmationRequired) {
		t.Fatalf("external refund without merchant confirmation: %v", err)
	}
	resolve.MerchantConfirmation = true
	resolved, action, err := svc.ApplyDiscrepancyAction(t.Context(), item.ID, 7, resolve)
	if err != nil || resolved.Status != "resolved" || resolved.ChannelRefundNo != "external-1" || action.RefundNo != "refund-1" {
		t.Fatalf("resolve: item=%v action=%v err=%v", resolved, action, err)
	}
	current, err := client.PaymentOrder.Get(t.Context(), order.ID)
	if err != nil || current.Status != "closed" {
		t.Fatalf("refund changed local order: %v %v", current, err)
	}
}

func TestResolvedRefundCannotBeReplayedAgainstDifferentEvidence(t *testing.T) {
	_, svc, item, gateway, order := seedDiscrepancy(t, "discrepancy_refund_replay")
	input := reconciliationsvc.DiscrepancyActionInput{OperationID: "resolve-refund", Version: item.Version, Action: "resolve_refund", Reason: "verified external full refund", MerchantConfirmation: true, RefundNo: "refund-r", RefundAmount: order.Amount, RefundCurrency: order.Currency}
	gateway.refundResult = &paymentsvc.RefundResult{Status: "succeeded", RefundNo: "refund-r", ChannelRefundNo: "external-r", Channel: "alipay", ChannelAccountID: order.ChannelAccountID, Amount: order.Amount, Currency: order.Currency, Raw: map[string]any{"out_trade_no": order.GatewayOrderNo, "trade_no": "verified-discrepant-capture"}}
	resolved, action, err := svc.ApplyDiscrepancyAction(t.Context(), item.ID, 15, input)
	if err != nil || resolved.Status != "resolved" {
		t.Fatalf("resolve refund item=%v err=%v", resolved, err)
	}
	replay, replayAction, err := svc.ApplyDiscrepancyAction(t.Context(), item.ID, 15, input)
	if err != nil || replayAction.ID != action.ID || replay.ID != resolved.ID {
		t.Fatalf("idempotent replay item=%v action=%v err=%v", replay, replayAction, err)
	}
}

func TestConfirmDiscrepancyFulfillmentRecordsOriginalEventAndRequiresNotificationToResolve(t *testing.T) {
	for _, confirmed := range []bool{false, true} {
		name := "webhook"
		if confirmed {
			name = "manual"
		}
		t.Run(name, func(t *testing.T) {
			testConfirmDiscrepancyFulfillment(t, confirmed)
		})
	}
}

func testConfirmDiscrepancyFulfillment(t *testing.T, confirmed bool) {
	client, svc, item, gateway, order := seedDiscrepancy(t, "discrepancy_fulfillment")
	confirm := reconciliationsvc.DiscrepancyActionInput{OperationID: "confirm", Version: item.Version, Action: "confirm_fulfillment", Reason: "merchant confirmed fulfillment", MerchantConfirmation: true}
	_, _, err := svc.ApplyDiscrepancyAction(t.Context(), item.ID, 7, confirm)
	if !errors.Is(err, reconciliationsvc.ErrDiscrepancyEvidenceRequired) {
		t.Fatalf("missing provider timestamp: %v", err)
	}
	paidAt := time.Now().UTC().Truncate(time.Second)
	gateway.result.ProviderPaidAt = &paidAt
	updated, action, err := svc.ApplyDiscrepancyAction(t.Context(), item.ID, 7, confirm)
	if err != nil || updated.Status != "processing" || updated.ResolutionPath != "fulfillment" || action.ToVersion != item.Version+1 {
		t.Fatalf("confirm: item=%v action=%v err=%v", updated, action, err)
	}
	current, err := client.PaymentOrder.Get(t.Context(), order.ID)
	if err != nil || current.Status != "paid" || current.ClosedAt == nil || current.PaidAt == nil || !current.PaidAt.Equal(paidAt) {
		t.Fatalf("corrected order=%v err=%v", current, err)
	}
	count, err := client.WebhookEvent.Query().Where(webhookevent.EventType(webhooksvc.EventPaymentSucceeded), webhookevent.ResourceID(order.GatewayOrderNo)).Count(t.Context())
	if err != nil || count != 1 {
		t.Fatalf("payment events=%d err=%v", count, err)
	}
	resolve := reconciliationsvc.DiscrepancyActionInput{OperationID: "resolve", Version: updated.Version, Action: "resolve_fulfillment", Reason: "attempt to close awaiting delivery"}
	_, _, err = svc.ApplyDiscrepancyAction(t.Context(), item.ID, 7, resolve)
	if !errors.Is(err, reconciliationsvc.ErrDiscrepancyEvidenceRequired) {
		t.Fatalf("resolve without confirmation: %v", err)
	}
	resolve.MerchantConfirmation = confirmed
	if !confirmed {
		if _, err := client.WebhookDelivery.Update().SetStatus("succeeded").SetSucceededAt(time.Now()).Save(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	resolved, _, err := svc.ApplyDiscrepancyAction(t.Context(), item.ID, 7, resolve)
	if err != nil || resolved.Status != "resolved" {
		t.Fatalf("resolve: item=%v err=%v", resolved, err)
	}
}

func seedDiscrepancy(t *testing.T, name string) (*ent.Client, reconciliationsvc.Service, *ent.PaymentDiscrepancy, *recoveryGateway, *ent.PaymentOrder) {
	t.Helper()
	client, orderService, order, account := seedPendingBoundOrder(t, name, time.Now().Add(time.Hour))
	t.Cleanup(func() { _ = client.Close() })
	order, err := orderService.CloseOrder(t.Context(), order.ID)
	if err != nil {
		t.Fatal(err)
	}
	gateway := &recoveryGateway{fakePaymentGateway: fakePaymentGateway{result: &paymentsvc.NotifyResult{
		Channel: "alipay", ChannelAccountID: account.ID, GatewayOrderNo: order.GatewayOrderNo,
		ChannelTradeNo: "verified-discrepant-capture", Status: "paid", Amount: order.Amount, Currency: order.Currency,
	}}}
	svc := reconciliationsvc.New(client, reconciliationsvc.WithOrderService(orderService), reconciliationsvc.WithPaymentGateway(gateway), reconciliationsvc.WithWebhookService(webhooksvc.New(client)))
	item, err := svc.RecordClosedPaymentDiscrepancy(t.Context(), order, reconciliationsvc.ClosedPaymentObservation{
		Channel: order.Channel, ChannelAccountID: account.ID, GatewayOrderNo: order.GatewayOrderNo,
		ChannelTradeNo: gateway.result.ChannelTradeNo, Status: "paid", Amount: order.Amount, Currency: order.Currency, Source: "query",
	})
	if err != nil {
		t.Fatal(err)
	}
	return client, svc, item, gateway, order
}
