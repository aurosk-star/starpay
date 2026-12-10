package service

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"time"

	"payment-gateway/ent"
	paymentsvc "payment-gateway/internal/domain/payments/service"
	refundrepo "payment-gateway/internal/domain/refunds/repository"
	webhooksvc "payment-gateway/internal/domain/webhooks/service"
)

var (
	ErrAppIDRequired            = errors.New("app_id is required")
	ErrGatewayOrderNoRequired   = errors.New("gateway_order_no is required")
	ErrMerchantRefundNoRequired = errors.New("merchant_refund_no is required")
	ErrInvalidRefundAmount      = errors.New("refund amount must be greater than zero")
	ErrRefundAmountExceedsPaid  = errors.New("refund amount exceeds paid amount")
	ErrRefundStatusNotAllowed   = errors.New("payment order status does not allow refund")
	ErrRefundCurrencyMismatch   = errors.New("refund currency does not match payment order")
	ErrIdempotencyConflict      = errors.New("refund idempotency conflict")
	ErrRefundNotRetryable       = errors.New("refund is not retryable")
)

type PaymentGateway interface {
	CreateRefund(context.Context, paymentsvc.CreateRefundInput) (*paymentsvc.RefundResult, error)
	QueryRefund(context.Context, paymentsvc.QueryRefundInput) (*paymentsvc.RefundResult, error)
}

type Service struct {
	client   *ent.Client
	refunds  refundrepo.Repository
	payments PaymentGateway
	webhooks webhooksvc.Service
	now      func() time.Time
	enqueuer Enqueuer
}

type Option func(*Service)

func WithPaymentGateway(gateway PaymentGateway) Option {
	return func(s *Service) { s.payments = gateway }
}
func WithWebhookService(webhooks webhooksvc.Service) Option {
	return func(s *Service) { s.webhooks = webhooks }
}
func WithNow(now func() time.Time) Option {
	return func(s *Service) {
		if now != nil {
			s.now = now
		}
	}
}
func WithDialect(name string) Option {
	return func(s *Service) { s.refunds = refundrepo.New(s.client, name) }
}
func WithEnqueuer(enqueuer Enqueuer) Option { return func(s *Service) { s.enqueuer = enqueuer } }

func New(client *ent.Client, options ...Option) Service {
	s := Service{client: client, refunds: refundrepo.New(client, "sqlite"), now: time.Now}
	for _, option := range options {
		option(&s)
	}
	return s
}

type CreateInput struct {
	AppID, GatewayOrderNo, MerchantRefundNo, Currency, Reason string
	Amount                                                    int64
	Metadata                                                  map[string]any
}

type ListInput struct {
	AppID, Status, Channel, GatewayOrderNo, MerchantRefundNo string
	Page, PageSize                                           int
}
type ListResult struct {
	Items                 []*ent.Refund `json:"items"`
	Total, Page, PageSize int
}

func (s Service) Create(ctx context.Context, input CreateInput) (*ent.Refund, bool, error) {
	input.AppID = strings.TrimSpace(input.AppID)
	input.GatewayOrderNo = strings.TrimSpace(input.GatewayOrderNo)
	input.MerchantRefundNo = strings.TrimSpace(input.MerchantRefundNo)
	input.Currency = strings.ToUpper(strings.TrimSpace(input.Currency))
	input.Reason = strings.TrimSpace(input.Reason)
	if input.Metadata == nil {
		input.Metadata = map[string]any{}
	}
	if input.AppID == "" {
		return nil, false, ErrAppIDRequired
	}
	if input.GatewayOrderNo == "" {
		return nil, false, ErrGatewayOrderNoRequired
	}
	if input.MerchantRefundNo == "" {
		return nil, false, ErrMerchantRefundNoRequired
	}
	if input.Amount <= 0 {
		return nil, false, ErrInvalidRefundAmount
	}
	if existing, err := s.refunds.FindByMerchant(ctx, input.AppID, input.MerchantRefundNo); err == nil {
		if sameRequest(existing, input) {
			return existing, false, nil
		}
		return nil, false, ErrIdempotencyConflict
	} else if !ent.IsNotFound(err) {
		return nil, false, err
	}
	refundNo, err := newRefundNo(s.now())
	if err != nil {
		return nil, false, err
	}
	created, _, err := s.refunds.Reserve(ctx, refundrepo.CreateInput{RefundNo: refundNo, AppID: input.AppID, GatewayOrderNo: input.GatewayOrderNo, MerchantRefundNo: input.MerchantRefundNo, Amount: input.Amount, Currency: input.Currency, Reason: input.Reason, Metadata: input.Metadata, Now: s.now()})
	if err != nil {
		switch {
		case errors.Is(err, refundrepo.ErrAmountUnavailable):
			return nil, false, ErrRefundAmountExceedsPaid
		case errors.Is(err, refundrepo.ErrOrderNotPaid), errors.Is(err, refundrepo.ErrOrderUnbound):
			return nil, false, ErrRefundStatusNotAllowed
		case errors.Is(err, refundrepo.ErrCurrencyMismatch):
			return nil, false, ErrRefundCurrencyMismatch
		}
		if existing, findErr := s.refunds.FindByMerchant(ctx, input.AppID, input.MerchantRefundNo); findErr == nil {
			if sameRequest(existing, input) {
				return existing, false, nil
			}
			return nil, false, ErrIdempotencyConflict
		}
		return nil, false, err
	}
	if s.payments == nil {
		return created, true, nil
	}
	updated, err := s.Process(ctx, created.ID)
	return updated, true, err
}

func (s Service) applyResult(ctx context.Context, current *ent.Refund, input refundrepo.ProviderResultInput) (*ent.Refund, error) {
	if s.webhooks.IsZero() || (input.Status != "succeeded" && input.Status != "failed") {
		updated, err := s.refunds.ApplyProviderResult(ctx, current.ID, input)
		if errors.Is(err, refundrepo.ErrRefundStateChanged) {
			return s.refunds.FindByID(ctx, current.ID)
		}
		return updated, err
	}
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	rollback := func(cause error) (*ent.Refund, error) {
		_ = tx.Rollback()
		return nil, cause
	}
	txRefunds := s.refunds.WithClient(tx.Client())
	updated, err := txRefunds.ApplyProviderResult(ctx, current.ID, input)
	if errors.Is(err, refundrepo.ErrRefundStateChanged) {
		_ = tx.Rollback()
		return s.refunds.FindByID(ctx, current.ID)
	}
	if err != nil {
		return rollback(err)
	}
	webhooks := s.webhooks.WithTransactionalClient(tx.Client())
	var event *ent.WebhookEvent
	if input.Status == "succeeded" {
		event, err = webhooks.RecordRefundSucceeded(ctx, updated)
	} else {
		event, err = webhooks.RecordRefundFailed(ctx, updated)
	}
	if err != nil {
		return rollback(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	updated.Unwrap()
	if err := s.webhooks.EnqueueEventDelivery(ctx, event.ID); err != nil {
		slog.Warn("enqueue refund webhook delivery", "refund_id", updated.ID, "event_id", event.ID, "error", err)
	}
	return updated, nil
}

func (s Service) Get(ctx context.Context, id int) (*ent.Refund, error) {
	return s.refunds.FindByID(ctx, id)
}
func (s Service) GetForApp(ctx context.Context, appID, refundNo string) (*ent.Refund, error) {
	return s.refunds.FindByRefundNoForApp(ctx, strings.TrimSpace(appID), strings.TrimSpace(refundNo))
}
func (s Service) GetByMerchantForApp(ctx context.Context, appID, merchantRefundNo string) (*ent.Refund, error) {
	return s.refunds.FindByMerchant(ctx, strings.TrimSpace(appID), strings.TrimSpace(merchantRefundNo))
}

func (s Service) List(ctx context.Context, input ListInput) (*ListResult, error) {
	repoInput := refundrepo.ListInput{AppID: strings.TrimSpace(input.AppID), Status: strings.ToLower(strings.TrimSpace(input.Status)), Channel: strings.ToLower(strings.TrimSpace(input.Channel)), GatewayOrderNo: strings.TrimSpace(input.GatewayOrderNo), MerchantRefundNo: strings.TrimSpace(input.MerchantRefundNo), Page: input.Page, PageSize: input.PageSize}
	items, total, err := s.refunds.List(ctx, repoInput)
	if err != nil {
		return nil, err
	}
	page, pageSize := input.Page, input.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return &ListResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (s Service) Process(ctx context.Context, id int) (*ent.Refund, error) {
	current, err := s.refunds.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if current.Status != "pending" || s.payments == nil {
		return current, nil
	}
	claimed, err := s.refunds.ClaimAttempt(ctx, current, s.now())
	if err != nil || !claimed {
		return current, err
	}
	attempt := current.AttemptCount + 1
	providerCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	input := refundrepo.ProviderResultInput{
		Status: "pending", Attempt: attempt, Snapshot: current.ProviderSnapshot,
	}
	var result *paymentsvc.RefundResult
	needsManual := current.Channel == "paypal" && current.ChannelRefundNo == "" && attempt > 1
	if needsManual {
		input.LastError = "PayPal refund result is unknown; verify the original refund in PayPal before taking further action"
	} else if attempt == 1 && current.ChannelRefundNo == "" {
		result, err = s.sendRefund(providerCtx, current)
	} else {
		result, err = s.payments.QueryRefund(providerCtx, paymentsvc.QueryRefundInput{Channel: current.Channel, ChannelAccountID: current.ChannelAccountID, GatewayOrderNo: current.GatewayOrderNo, ChannelTradeNo: current.ChannelTradeNo, RefundNo: current.RefundNo, ChannelRefundNo: current.ChannelRefundNo})
		if errors.Is(err, paymentsvc.ErrRefundNotFound) && current.ChannelRefundNo == "" && (current.Channel == "wechat" || current.Channel == "alipay") {
			result, err = s.sendRefund(providerCtx, current)
		}
	}
	switch {
	case err != nil:
		input.LastError = err.Error()
	case result != nil:
		if result.Raw != nil {
			input.Snapshot = result.Raw
		}
		input.ChannelRefundNo = result.ChannelRefundNo
		input.Status = strings.ToLower(strings.TrimSpace(result.Status))
		input.FailureReason = result.FailureReason
		if input.Status == "succeeded" && (result.Amount != current.Amount || !strings.EqualFold(result.Currency, current.Currency)) {
			input.Status, input.LastError = "pending", "provider refund amount or currency mismatch"
		}
	}
	input.Now = s.now()
	if !needsManual && attempt < 8 {
		next := input.Now.Add(refundRetryDelay(attempt))
		input.NextAttemptAt = &next
	} else if input.Status == "pending" && input.LastError == "" {
		input.LastError = "provider refund still unconfirmed after automatic retries"
	}
	if current.Channel == "paypal" && current.ChannelRefundNo == "" && input.ChannelRefundNo != "" {
		// Keep PayPal's query key even if the terminal status and its webhook roll back.
		saveCtx, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		saveErr := s.refunds.SaveProviderRefundReference(saveCtx, id, attempt, input.ChannelRefundNo)
		cancelSave()
		if errors.Is(saveErr, refundrepo.ErrRefundStateChanged) {
			return s.refunds.FindByID(ctx, id)
		}
		if saveErr != nil {
			return nil, saveErr
		}
	}
	return s.applyResult(ctx, current, input)
}

func (s Service) sendRefund(ctx context.Context, current *ent.Refund) (*paymentsvc.RefundResult, error) {
	order, err := s.client.PaymentOrder.Get(ctx, current.PaymentOrderID)
	if err != nil {
		return nil, err
	}
	return s.payments.CreateRefund(ctx, paymentsvc.CreateRefundInput{
		Channel: current.Channel, ChannelAccountID: current.ChannelAccountID, GatewayOrderNo: current.GatewayOrderNo,
		ProviderOrderNo: current.ProviderOrderNo, ChannelTradeNo: current.ChannelTradeNo, RefundNo: current.RefundNo,
		Amount: current.Amount, OriginalAmount: order.Amount, Currency: current.Currency, Reason: current.Reason,
	})
}

func (s Service) Retry(ctx context.Context, id int) (*ent.Refund, error) {
	current, err := s.refunds.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if current.Status != "pending" || current.NextAttemptAt != nil || (current.Channel == "paypal" && current.ChannelRefundNo == "") {
		return nil, ErrRefundNotRetryable
	}
	item, err := s.refunds.ResetForRetry(ctx, id, s.now())
	if err != nil {
		if errors.Is(err, refundrepo.ErrRefundStateChanged) {
			return nil, ErrRefundNotRetryable
		}
		return nil, err
	}
	if s.enqueuer != nil {
		if err := s.enqueuer.EnqueueRefund(ctx, item.ID); err != nil {
			slog.Warn("enqueue refund query", "refund_id", item.ID, "error", err)
		}
	}
	return item, nil
}

func (s Service) ScanDue(ctx context.Context, limit int) (int, error) {
	items, err := s.refunds.ListDue(ctx, s.now(), limit)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, item := range items {
		if s.enqueuer != nil {
			if err := s.enqueuer.EnqueueRefund(ctx, item.ID); err != nil {
				return count, err
			}
		} else if _, err := s.Process(ctx, item.ID); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func refundRetryDelay(attempt int) time.Duration {
	delays := []time.Duration{2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 6 * time.Hour, 24 * time.Hour}
	if attempt < 1 {
		attempt = 1
	}
	if attempt > len(delays) {
		attempt = len(delays)
	}
	return delays[attempt-1]
}

func sameRequest(existing *ent.Refund, input CreateInput) bool {
	return existing.AppID == input.AppID && existing.GatewayOrderNo == input.GatewayOrderNo && existing.MerchantRefundNo == input.MerchantRefundNo && existing.Amount == input.Amount && strings.EqualFold(existing.Currency, input.Currency) && existing.Reason == input.Reason && reflect.DeepEqual(existing.Metadata, input.Metadata)
}

func newRefundNo(now time.Time) (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	encoded := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:]))
	return "rf_" + now.UTC().Format("20060102") + "_" + encoded, nil
}
