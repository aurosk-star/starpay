package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"payment-gateway/ent"
	"payment-gateway/ent/paymentorder"
	"payment-gateway/ent/predicate"
	"payment-gateway/ent/refund"
	paymentsvc "payment-gateway/internal/domain/payments/service"
	reconciliationrepo "payment-gateway/internal/domain/reconciliations/repository"
	webhookrepo "payment-gateway/internal/domain/webhooks/repository"
	webhooksvc "payment-gateway/internal/domain/webhooks/service"
)

var (
	ErrDiscrepancyActionInvalid        = errors.New("invalid discrepancy action")
	ErrDiscrepancyConfirmationRequired = errors.New("merchant confirmation is required")
	ErrDiscrepancyEvidenceRequired     = errors.New("additional verified channel evidence is required")
	ErrDiscrepancyConflict             = reconciliationrepo.ErrDiscrepancyConflict
)

type DiscrepancyActionInput struct {
	OperationID          string `json:"operation_id"`
	Version              int    `json:"version"`
	Action               string `json:"action"`
	Reason               string `json:"reason"`
	MerchantConfirmation bool   `json:"merchant_confirmation"`
	RefundNo             string `json:"refund_no"`
	ChannelRefundNo      string `json:"channel_refund_no"`
	RefundAmount         int64  `json:"refund_amount"`
	RefundCurrency       string `json:"refund_currency"`
}

type DiscrepancyDetail struct {
	Discrepancy     *ent.PaymentDiscrepancy
	Actions         []*ent.PaymentDiscrepancyAction
	Order           *ent.PaymentOrder
	WebhookDelivery *ent.WebhookDelivery
}

type refundQueryGateway interface {
	QueryRefund(context.Context, paymentsvc.QueryRefundInput) (*paymentsvc.RefundResult, error)
}

func WithWebhookService(webhooks webhooksvc.Service) Option {
	return func(s *Service) { s.webhooks = webhooks }
}

func (s Service) GetDiscrepancyDetail(ctx context.Context, id int) (*DiscrepancyDetail, error) {
	item, err := s.GetDiscrepancy(ctx, id)
	if err != nil {
		return nil, err
	}
	actions, err := s.reconciliations.ListDiscrepancyActions(ctx, id)
	if err != nil {
		return nil, err
	}
	order, err := s.client.PaymentOrder.Get(ctx, item.PaymentOrderID)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}
	_, delivery, err := s.discrepancyWebhook(ctx, s.client, item.GatewayOrderNo)
	if err != nil {
		return nil, err
	}
	return &DiscrepancyDetail{Discrepancy: item, Actions: actions, Order: order, WebhookDelivery: delivery}, nil
}

func (s Service) ApplyDiscrepancyAction(ctx context.Context, id, operatorID int, input DiscrepancyActionInput) (*ent.PaymentDiscrepancy, *ent.PaymentDiscrepancyAction, error) {
	input.OperationID = strings.TrimSpace(input.OperationID)
	input.Action = strings.ToLower(strings.TrimSpace(input.Action))
	input.Reason = strings.TrimSpace(input.Reason)
	input.RefundNo = strings.TrimSpace(input.RefundNo)
	input.ChannelRefundNo = strings.TrimSpace(input.ChannelRefundNo)
	if operatorID <= 0 || input.Version <= 0 || input.OperationID == "" || len(input.OperationID) > 100 || input.Reason == "" || len(input.Reason) > 1000 || len(input.RefundNo) > 200 || len(input.ChannelRefundNo) > 200 {
		return nil, nil, ErrDiscrepancyActionInvalid
	}
	item, previous, err := s.priorDiscrepancyAction(ctx, id, operatorID, input)
	if err != nil || previous != nil {
		return item, previous, err
	}
	if item.Version != input.Version {
		return nil, nil, ErrDiscrepancyConflict
	}
	if (input.RefundNo != "" || input.ChannelRefundNo != "" || input.RefundAmount != 0 || input.RefundCurrency != "") && input.Action != "resolve_refund" {
		return nil, nil, ErrDiscrepancyActionInvalid
	}
	params := reconciliationrepo.DiscrepancyActionInput{
		DiscrepancyID: id, OperationID: input.OperationID, OperatorID: operatorID,
		Action: input.Action, Reason: input.Reason, MerchantConfirmation: input.MerchantConfirmation,
		Evidence: map[string]any{},
	}
	var next string
	var paidAt *time.Time
	switch input.Action {
	case "review":
		if item.Status != "open" {
			return nil, nil, ErrDiscrepancyConflict
		}
		next = "open"
	case "claim_refund", "confirm_fulfillment":
		if item.Status != "open" || item.ResolutionPath != "" || item.Kind != DiscrepancyClosedButPaid {
			return nil, nil, ErrDiscrepancyConflict
		}
		if !input.MerchantConfirmation {
			return nil, nil, ErrDiscrepancyConfirmationRequired
		}
		order, err := s.discrepancyOrder(ctx, item, "closed")
		if err != nil {
			return nil, nil, err
		}
		competing, err := s.reconciliations.HasCompetingDiscrepancy(ctx, item.PaymentOrderID, id)
		if err != nil {
			return nil, nil, err
		}
		if input.Action == "confirm_fulfillment" && competing {
			return nil, nil, ErrDiscrepancyConflict
		}
		if input.Action == "claim_refund" {
			if s.payments == nil {
				return nil, nil, ErrDiscrepancyEvidenceRequired
			}
			result, err := s.payments.QueryPayment(ctx, paymentsvc.QueryPaymentInput{Order: order})
			if err != nil {
				return nil, nil, err
			}
			if !matchesPaidCapture(result, item) {
				return nil, nil, ErrDiscrepancyEvidenceRequired
			}
			params.ResolutionPath = "refund"
			params.Evidence = map[string]any{"channel_trade_no": result.ChannelTradeNo, "provider_snapshot": result.Raw}
		} else {
			params.ResolutionPath = "fulfillment"
			if s.webhooks.IsZero() || s.payments == nil {
				return nil, nil, ErrDiscrepancyEvidenceRequired
			}
			result, err := s.payments.QueryPayment(ctx, paymentsvc.QueryPaymentInput{Order: order})
			if err != nil {
				return nil, nil, err
			}
			if !verifiedFulfillment(result, item, order, s.now()) {
				return nil, nil, ErrDiscrepancyEvidenceRequired
			}
			paidAt = result.ProviderPaidAt
			params.Evidence = map[string]any{"provider_paid_at": paidAt, "channel_trade_no": result.ChannelTradeNo, "provider_snapshot": result.Raw}
		}
		next = "processing"
	case "resolve_refund":
		if item.Kind != DiscrepancyClosedButPaid || !((item.Status == "processing" && item.ResolutionPath == "refund") ||
			(item.Status == "open" && item.ResolutionPath == "")) {
			return nil, nil, ErrDiscrepancyConflict
		}
		if !input.MerchantConfirmation {
			return nil, nil, ErrDiscrepancyConfirmationRequired
		}
		order, err := s.discrepancyOrder(ctx, item, "closed")
		if err != nil {
			return nil, nil, err
		}
		if item.Status == "open" {
			competing, err := s.reconciliations.HasCompetingDiscrepancy(ctx, item.PaymentOrderID, id)
			if err != nil {
				return nil, nil, err
			}
			if competing {
				return nil, nil, ErrDiscrepancyConflict
			}
		}
		p, err := s.verifyDiscrepancyRefund(ctx, item, order, input)
		if err != nil {
			return nil, nil, err
		}
		params.RefundNo, params.ChannelRefundNo, params.Evidence = input.RefundNo, p.ChannelRefundNo, p.Raw
		params.Evidence["verified_amount"] = p.Amount
		params.Evidence["verified_currency"] = p.Currency
		if item.Status == "open" {
			params.ResolutionPath = "refund"
		}
		next = "resolved"
	case "resolve_fulfillment":
		if item.Status != "processing" || item.ResolutionPath != "fulfillment" {
			return nil, nil, ErrDiscrepancyConflict
		}
		next = "resolved"
	default:
		return nil, nil, ErrDiscrepancyActionInvalid
	}
	var updated *ent.PaymentDiscrepancy
	var action *ent.PaymentDiscrepancyAction
	var eventID int
	if paidAt != nil || input.Action == "resolve_fulfillment" {
		updated, action, eventID, err = s.commitDiscrepancyAction(ctx, item, params, next, paidAt)
	} else {
		updated, action, err = s.applyActionAtomically(ctx, item, params, next)
	}
	if errors.Is(err, ErrDiscrepancyConflict) {
		if current, prior, lookupErr := s.priorDiscrepancyAction(ctx, id, operatorID, input); lookupErr == nil && prior != nil {
			return current, prior, nil
		}
	}
	if err == nil && eventID > 0 {
		if enqueueErr := s.webhooks.EnqueueEventDelivery(ctx, eventID); enqueueErr != nil {
			slog.Warn("schedule corrected payment webhook", "discrepancy_id", id, "event_id", eventID, "error", enqueueErr)
		}
	}
	return updated, action, err
}

func (s Service) priorDiscrepancyAction(ctx context.Context, id, operatorID int, input DiscrepancyActionInput) (*ent.PaymentDiscrepancy, *ent.PaymentDiscrepancyAction, error) {
	item, err := s.GetDiscrepancy(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	previous, err := s.reconciliations.FindDiscrepancyAction(ctx, id, input.OperationID)
	if ent.IsNotFound(err) {
		return item, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if previous.OperatorID != operatorID || previous.Action != input.Action || previous.Reason != input.Reason ||
		previous.FromVersion != input.Version || previous.MerchantConfirmation != input.MerchantConfirmation ||
		previous.RefundNo != input.RefundNo || (input.ChannelRefundNo != "" && previous.ChannelRefundNo != input.ChannelRefundNo) ||
		(previous.Action == "resolve_refund" && input.RefundAmount != 0 && (previous.Evidence["verified_amount"] != float64(input.RefundAmount) && previous.Evidence["verified_amount"] != input.RefundAmount || previous.Evidence["verified_currency"] != input.RefundCurrency)) {
		return nil, nil, ErrDiscrepancyConflict
	}
	return item, previous, nil
}

func (s Service) discrepancyOrder(ctx context.Context, item *ent.PaymentDiscrepancy, status string) (*ent.PaymentOrder, error) {
	if item.PaymentOrderID <= 0 || item.Channel == nil || item.ChannelAccountID == nil || item.ChannelTradeNo == nil || item.ReportedAmount == nil || item.ReportedCurrency == nil {
		return nil, ErrDiscrepancyEvidenceRequired
	}
	return s.client.PaymentOrder.Query().Where(discrepancyOrderMatch(item, status)...).Only(ctx)
}

func discrepancyOrderMatch(item *ent.PaymentDiscrepancy, status string) []predicate.PaymentOrder {
	return []predicate.PaymentOrder{
		paymentorder.ID(item.PaymentOrderID), paymentorder.Status(status), paymentorder.ClosedAtNotNil(),
		paymentorder.GatewayOrderNo(item.GatewayOrderNo), paymentorder.Channel(*item.Channel),
		paymentorder.ChannelAccountID(*item.ChannelAccountID), paymentorder.Amount(*item.ReportedAmount),
		paymentorder.Currency(*item.ReportedCurrency),
	}
}

func verifiedFulfillment(result *paymentsvc.NotifyResult, item *ent.PaymentDiscrepancy, order *ent.PaymentOrder, now time.Time) bool {
	return matchesPaidCapture(result, item) && result.ProviderPaidAt != nil &&
		!result.ProviderPaidAt.Before(order.CreatedAt.Truncate(time.Second)) && !result.ProviderPaidAt.After(now.Add(time.Minute))
}

func matchesPaidCapture(result *paymentsvc.NotifyResult, item *ent.PaymentDiscrepancy) bool {
	return result != nil && result.Status == "paid" &&
		result.GatewayOrderNo == item.GatewayOrderNo && result.ChannelTradeNo == *item.ChannelTradeNo &&
		result.ChannelAccountID == *item.ChannelAccountID && strings.EqualFold(result.Channel, *item.Channel) &&
		result.Amount == *item.ReportedAmount && strings.EqualFold(result.Currency, *item.ReportedCurrency)
}

func (s Service) verifyDiscrepancyRefund(ctx context.Context, item *ent.PaymentDiscrepancy, order *ent.PaymentOrder, input DiscrepancyActionInput) (*paymentsvc.RefundResult, error) {
	queryer, ok := s.payments.(refundQueryGateway)
	if !ok || (input.RefundNo == "" && input.ChannelRefundNo == "") || input.RefundAmount != order.Amount ||
		strings.TrimSpace(input.RefundCurrency) == "" {
		return nil, ErrDiscrepancyEvidenceRequired
	}
	result, err := queryer.QueryRefund(ctx, paymentsvc.QueryRefundInput{
		Channel: *item.Channel, ChannelAccountID: *item.ChannelAccountID, GatewayOrderNo: item.GatewayOrderNo,
		ChannelTradeNo: *item.ChannelTradeNo, RefundNo: input.RefundNo, ChannelRefundNo: input.ChannelRefundNo,
	})
	if err != nil {
		return nil, err
	}
	if result == nil || result.Status != "succeeded" || result.ChannelRefundNo == "" ||
		!strings.EqualFold(result.Channel, *item.Channel) || result.ChannelAccountID != *item.ChannelAccountID ||
		result.Amount != input.RefundAmount || !strings.EqualFold(result.Currency, input.RefundCurrency) ||
		!strings.EqualFold(result.Currency, order.Currency) ||
		(input.RefundNo != "" && result.RefundNo != input.RefundNo) ||
		(input.ChannelRefundNo != "" && result.ChannelRefundNo != input.ChannelRefundNo) ||
		!refundMatchesCapture(result.Raw, *item.Channel, item.GatewayOrderNo, *item.ChannelTradeNo) {
		return nil, ErrDiscrepancyEvidenceRequired
	}
	return result, nil
}

func (s Service) applyActionAtomically(ctx context.Context, item *ent.PaymentDiscrepancy, input reconciliationrepo.DiscrepancyActionInput, next string) (*ent.PaymentDiscrepancy, *ent.PaymentDiscrepancyAction, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	updated, action, err := reconciliationrepo.New(tx.Client()).ApplyDiscrepancyAction(ctx, input, item.Status, next, item.Version)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	updated.Unwrap()
	action.Unwrap()
	return updated, action, nil
}

func refundMatchesCapture(snapshot map[string]any, channel, orderNo, tradeNo string) bool {
	switch channel {
	case "alipay":
		return snapshot["out_trade_no"] == orderNo && snapshot["trade_no"] == tradeNo
	case "wechat":
		return snapshot["out_trade_no"] == orderNo && snapshot["transaction_id"] == tradeNo
	case "paypal":
		return snapshot["capture_id"] == tradeNo
	default:
		return false
	}
}

func (s Service) commitDiscrepancyAction(ctx context.Context, item *ent.PaymentDiscrepancy, input reconciliationrepo.DiscrepancyActionInput, next string, paidAt *time.Time) (*ent.PaymentDiscrepancy, *ent.PaymentDiscrepancyAction, int, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return nil, nil, 0, err
	}
	defer tx.Rollback()
	txClient := tx.Client()
	updated, action, err := reconciliationrepo.New(txClient).ApplyDiscrepancyAction(ctx, input, item.Status, next, item.Version)
	if err != nil {
		return nil, nil, 0, err
	}
	var eventID int
	if paidAt != nil {
		order, err := txClient.PaymentOrder.UpdateOneID(item.PaymentOrderID).Where(discrepancyOrderMatch(item, "closed")...).
			SetStatus("paid").SetPaidAt(*paidAt).SetChannelTradeNo(*item.ChannelTradeNo).Save(ctx)
		if ent.IsNotFound(err) {
			return nil, nil, 0, ErrDiscrepancyConflict
		}
		if err != nil {
			return nil, nil, 0, err
		}
		competing, err := reconciliationrepo.New(txClient).HasCompetingDiscrepancy(ctx, item.PaymentOrderID, item.ID)
		if err != nil {
			return nil, nil, 0, err
		}
		if competing {
			return nil, nil, 0, ErrDiscrepancyConflict
		}
		refundExists, err := txClient.Refund.Query().Where(refund.PaymentOrderID(order.ID), refund.StatusNotIn("failed", "closed")).Exist(ctx)
		if err != nil {
			return nil, nil, 0, err
		}
		if refundExists {
			return nil, nil, 0, ErrDiscrepancyConflict
		}
		event, _, err := s.discrepancyWebhook(ctx, txClient, item.GatewayOrderNo)
		if err != nil {
			return nil, nil, 0, err
		}
		if event != nil {
			return nil, nil, 0, ErrDiscrepancyConflict
		}
		event, err = s.webhooks.WithTransactionalClient(txClient).RecordPaymentSucceeded(ctx, order)
		if err != nil {
			return nil, nil, 0, err
		}
		eventID = event.ID
	}
	if input.Action == "resolve_fulfillment" {
		if item.ChannelTradeNo == nil {
			return nil, nil, 0, ErrDiscrepancyEvidenceRequired
		}
		event, delivery, err := s.discrepancyWebhook(ctx, txClient, item.GatewayOrderNo)
		if err != nil {
			return nil, nil, 0, err
		}
		paid, err := txClient.PaymentOrder.Query().Where(paymentorder.ID(item.PaymentOrderID), paymentorder.Status("paid"), paymentorder.ChannelTradeNo(*item.ChannelTradeNo)).Exist(ctx)
		if err != nil {
			return nil, nil, 0, err
		}
		if event == nil || !paid || ((delivery == nil || delivery.Status != "succeeded") && !input.MerchantConfirmation) {
			return nil, nil, 0, ErrDiscrepancyEvidenceRequired
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, 0, err
	}
	updated.Unwrap()
	action.Unwrap()
	return updated, action, eventID, nil
}

func (s Service) discrepancyWebhook(ctx context.Context, client *ent.Client, orderNo string) (*ent.WebhookEvent, *ent.WebhookDelivery, error) {
	repo := webhookrepo.New(client)
	event, err := repo.FindEventByResource(ctx, webhooksvc.EventPaymentSucceeded, webhooksvc.ResourcePaymentOrder, orderNo)
	if ent.IsNotFound(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	delivery, err := repo.FindDeliveryByEventID(ctx, event.ID)
	if ent.IsNotFound(err) {
		return event, nil, nil
	}
	return event, delivery, err
}
