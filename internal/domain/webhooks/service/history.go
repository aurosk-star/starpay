package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"payment-gateway/ent"
	"payment-gateway/ent/paymentorder"
	"payment-gateway/ent/refund"
)

var (
	ErrHistoryScope         = errors.New("a supported success event and an explicit time range are required")
	ErrHistoryTargetChanged = errors.New("confirm the application's current notification URL before repairing")
)

type HistoryInput struct {
	EventType      string
	From, To       time.Time
	AfterID, Limit int
}

type HistoryItem struct {
	ID            int    `json:"id"`
	AppID         string `json:"app_id"`
	ResourceID    string `json:"resource_id"`
	Status        string `json:"status"`
	DeliveryID    int    `json:"delivery_id,omitempty"`
	CurrentTarget string `json:"current_target,omitempty"`
}

type HistoryPage struct {
	Items       []HistoryItem `json:"items"`
	NextAfterID int           `json:"next_after_id,omitempty"`
}

func (s Service) AuditHistory(ctx context.Context, input HistoryInput) (*HistoryPage, error) {
	if input.From.IsZero() || !input.To.After(input.From) || input.AfterID < 0 {
		return nil, ErrHistoryScope
	}
	if input.Limit < 1 || input.Limit > 100 {
		input.Limit = 100
	}
	page := &HistoryPage{Items: []HistoryItem{}}
	var resourceType string
	var candidates []HistoryItem
	switch input.EventType {
	case EventPaymentSucceeded:
		resourceType = ResourcePaymentOrder
		orders, err := s.client.PaymentOrder.Query().Where(
			paymentorder.IDGT(input.AfterID), paymentorder.Status("paid"),
			paymentorder.Or(paymentorder.And(paymentorder.PaidAtGTE(input.From), paymentorder.PaidAtLT(input.To)),
				paymentorder.And(paymentorder.PaidAtIsNil(), paymentorder.UpdatedAtGTE(input.From), paymentorder.UpdatedAtLT(input.To))),
		).Order(ent.Asc(paymentorder.FieldID)).Limit(input.Limit + 1).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, order := range orders {
			candidates = append(candidates, HistoryItem{ID: order.ID, AppID: order.AppID, ResourceID: order.GatewayOrderNo})
		}
	case EventRefundSucceeded:
		resourceType = ResourceRefund
		refunds, err := s.client.Refund.Query().Where(
			refund.IDGT(input.AfterID), refund.Status("succeeded"),
			refund.Or(refund.And(refund.SucceededAtGTE(input.From), refund.SucceededAtLT(input.To)),
				refund.And(refund.SucceededAtIsNil(), refund.UpdatedAtGTE(input.From), refund.UpdatedAtLT(input.To))),
		).Order(ent.Asc(refund.FieldID)).Limit(input.Limit + 1).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range refunds {
			candidates = append(candidates, HistoryItem{ID: item.ID, AppID: item.AppID, ResourceID: item.RefundNo})
		}
	default:
		return nil, ErrHistoryScope
	}
	if len(candidates) > input.Limit {
		candidates = candidates[:input.Limit]
		page.NextAfterID = candidates[len(candidates)-1].ID
	}
	for _, item := range candidates {
		item.Status = "missing_event"
		event, err := s.webhooks.FindEventByResource(ctx, input.EventType, resourceType, item.ResourceID)
		if err == nil {
			delivery, err := s.webhooks.FindDeliveryByEventID(ctx, event.ID)
			if err == nil {
				item.Status, item.DeliveryID = delivery.Status, delivery.ID
				page.Items = append(page.Items, item)
				continue
			}
			if !ent.IsNotFound(err) {
				return nil, err
			}
			item.Status = "missing_delivery"
		} else if !ent.IsNotFound(err) {
			return nil, err
		}
		app, err := s.apps.FindByAppID(ctx, item.AppID)
		if err == nil {
			item.CurrentTarget = strings.TrimSpace(app.NotifyURL)
		} else if !ent.IsNotFound(err) {
			return nil, err
		}
		if item.CurrentTarget == "" {
			item.Status = "no_notify_url"
		}
		page.Items = append(page.Items, item)
	}
	return page, nil
}

func (s Service) RepairHistory(ctx context.Context, eventType string, id int, confirmedTarget string) (*ent.WebhookDelivery, error) {
	confirmedTarget = strings.TrimSpace(confirmedTarget)
	if confirmedTarget == "" {
		return nil, ErrHistoryTargetChanged
	}
	delivery, err := s.repairHistory(ctx, eventType, id, confirmedTarget)
	if ent.IsConstraintError(err) {
		return s.repairHistory(ctx, eventType, id, confirmedTarget)
	}
	return delivery, err
}

func (s Service) repairHistory(ctx context.Context, eventType string, id int, confirmedTarget string) (*ent.WebhookDelivery, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	snapshot := s.WithTransactionalClient(tx.Client())
	var input ResourceEventInput
	switch eventType {
	case EventPaymentSucceeded:
		order, err := tx.PaymentOrder.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if order.Status != "paid" {
			return nil, ErrHistoryScope
		}
		input = ResourceEventInput{EventType: eventType, AppID: order.AppID, ResourceType: ResourcePaymentOrder,
			ResourceID: order.GatewayOrderNo, GatewayOrderNo: order.GatewayOrderNo, PaymentOrderID: order.ID, Payload: paymentSucceededPayload(order)}
	case EventRefundSucceeded:
		item, err := tx.Refund.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if item.Status != "succeeded" {
			return nil, ErrHistoryScope
		}
		input = ResourceEventInput{EventType: eventType, AppID: item.AppID, ResourceType: ResourceRefund,
			ResourceID: item.RefundNo, GatewayOrderNo: item.GatewayOrderNo, RefundNo: item.RefundNo,
			PaymentOrderID: item.PaymentOrderID, Payload: refundSucceededPayload(item)}
	default:
		return nil, ErrHistoryScope
	}
	app, err := snapshot.apps.FindByAppID(ctx, input.AppID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(app.NotifyURL) != confirmedTarget {
		return nil, ErrHistoryTargetChanged
	}
	existing, err := snapshot.webhooks.FindEventByResource(ctx, eventType, input.ResourceType, input.ResourceID)
	if err == nil {
		delivery, err := snapshot.webhooks.FindDeliveryByEventID(ctx, existing.ID)
		if err == nil {
			delivery.Unwrap()
			return delivery, nil
		}
		if !ent.IsNotFound(err) {
			return nil, err
		}
	} else if !ent.IsNotFound(err) {
		return nil, err
	}
	event, err := snapshot.RecordResourceEvent(ctx, input)
	if err != nil {
		return nil, err
	}
	delivery, err := snapshot.webhooks.FindDeliveryByEventID(ctx, event.ID)
	if err != nil {
		return nil, err
	}
	if delivery.TargetURL != confirmedTarget {
		return nil, ErrHistoryTargetChanged
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	delivery.Unwrap()
	if err := s.enqueueDelivery(ctx, delivery.ID); err != nil {
		slog.Warn("enqueue repaired webhook delivery", "delivery_id", delivery.ID, "error", err)
	}
	return delivery, nil
}
