package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"payment-gateway/ent"
	ordersvc "payment-gateway/internal/domain/orders/service"
	paymentsvc "payment-gateway/internal/domain/payments/service"
	reconciliationrepo "payment-gateway/internal/domain/reconciliations/repository"
	webhooksvc "payment-gateway/internal/domain/webhooks/service"
)

const maxAttempts = 8

const (
	closeCheckInitialDelay   = 5 * time.Minute
	closeCheckSecondDelay    = time.Hour
	closeCheckFinalDelay     = 24 * time.Hour
	DiscrepancyClosedButPaid = "closed_but_paid"
)

var (
	ErrOrderNotEligible         = errors.New("payment order is not eligible for reconciliation")
	ErrCloseCheckOrderRequired  = errors.New("closed payment order is required")
	ErrClosedPaymentNotVerified = errors.New("provider payment does not match the closed order")
)

type PaymentGateway interface {
	QueryPayment(context.Context, paymentsvc.QueryPaymentInput) (*paymentsvc.NotifyResult, error)
	ClosePayment(context.Context, paymentsvc.ClosePaymentInput) error
}

type OrderService interface {
	FindOrder(context.Context, int) (*ent.PaymentOrder, error)
	ApplyPaymentResult(context.Context, int, ordersvc.PaymentResultInput) (*ent.PaymentOrder, error)
	CloseExpiredPendingOrder(context.Context, int) (bool, error)
}

type Service struct {
	client            *ent.Client
	reconciliations   reconciliationrepo.Repository
	payments          PaymentGateway
	orders            OrderService
	now               func() time.Time
	enqueuer          Enqueuer
	closeEnqueuer     CloseCheckEnqueuer
	webhooks          webhooksvc.Service
	closeQueryLimiter CloseQueryLimiter
}

type CloseQueryLimiter interface {
	AllowCloseQuery(context.Context, int) (bool, error)
}

type ListInput struct {
	Status         string
	Channel        string
	GatewayOrderNo string
	Page           int
	PageSize       int
}

type ListResult struct {
	Items    []*ent.PaymentReconciliation `json:"items"`
	Total    int                          `json:"total"`
	Page     int                          `json:"page"`
	PageSize int                          `json:"page_size"`
}

type DiscrepancyListInput struct {
	Status         string
	Kind           string
	Channel        string
	GatewayOrderNo string
	Page           int
	PageSize       int
}

type DiscrepancyListResult struct {
	Items    []*ent.PaymentDiscrepancy `json:"items"`
	Total    int                       `json:"total"`
	Page     int                       `json:"page"`
	PageSize int                       `json:"page_size"`
}

type CloseCheckListInput = reconciliationrepo.CloseCheckListInput

type CloseCheckListResult struct {
	Items    []*ent.PaymentCloseCheck `json:"items"`
	Total    int                      `json:"total"`
	Page     int                      `json:"page"`
	PageSize int                      `json:"page_size"`
}

type Option func(*Service)

func WithPaymentGateway(gateway PaymentGateway) Option {
	return func(s *Service) { s.payments = gateway }
}

func WithOrderService(orders OrderService) Option {
	return func(s *Service) { s.orders = orders }
}

func WithNow(now func() time.Time) Option {
	return func(s *Service) {
		if now != nil {
			s.now = now
		}
	}
}

func WithEnqueuer(enqueuer Enqueuer) Option {
	return func(s *Service) { s.enqueuer = enqueuer }
}

func WithCloseCheckEnqueuer(enqueuer CloseCheckEnqueuer) Option {
	return func(s *Service) { s.closeEnqueuer = enqueuer }
}

func WithCloseQueryLimiter(limiter CloseQueryLimiter) Option {
	return func(s *Service) { s.closeQueryLimiter = limiter }
}

func New(client *ent.Client, options ...Option) Service {
	s := Service{client: client, reconciliations: reconciliationrepo.New(client), now: time.Now}
	for _, option := range options {
		option(&s)
	}
	return s
}

func (s Service) WithTransactionalClient(client *ent.Client) Service {
	clone := s
	clone.client = client
	clone.reconciliations = reconciliationrepo.New(client)
	clone.enqueuer = nil
	clone.closeEnqueuer = nil
	return clone
}

func (s Service) EnsureCloseCheck(ctx context.Context, order *ent.PaymentOrder, closeSource string) (*ent.PaymentCloseCheck, error) {
	if order == nil || order.Status != "closed" {
		return nil, ErrCloseCheckOrderRequired
	}
	closeSource = strings.TrimSpace(closeSource)
	if closeSource == "" {
		closeSource = "unknown"
	}
	nextAttemptAt := s.now().Add(closeCheckInitialDelay)
	if order.ClosedAt != nil {
		nextAttemptAt = order.ClosedAt.Add(closeCheckInitialDelay)
	}
	return s.reconciliations.EnsureCloseCheck(ctx, reconciliationrepo.CloseCheckInput{
		Order: order, CloseSource: closeSource, NextAttemptAt: nextAttemptAt,
	})
}

func (s Service) EnqueueCloseCheck(ctx context.Context, id int) error {
	if s.closeEnqueuer == nil {
		return nil
	}
	return s.closeEnqueuer.EnqueuePaymentCloseCheck(ctx, id)
}

type ClosedPaymentObservation struct {
	Channel          string
	ChannelAccountID int
	GatewayOrderNo   string
	ChannelTradeNo   string
	Status           string
	Amount           int64
	Currency         string
	ProviderPaidAt   *time.Time
	Source           string
	Snapshot         map[string]any
}

func (s Service) RecordClosedPaymentDiscrepancy(ctx context.Context, order *ent.PaymentOrder, observation ClosedPaymentObservation) (*ent.PaymentDiscrepancy, error) {
	if order == nil || order.Status != "closed" {
		return nil, ErrCloseCheckOrderRequired
	}
	observation.Channel = strings.ToLower(strings.TrimSpace(observation.Channel))
	observation.GatewayOrderNo = strings.TrimSpace(observation.GatewayOrderNo)
	observation.ChannelTradeNo = strings.TrimSpace(observation.ChannelTradeNo)
	observation.Status = strings.ToLower(strings.TrimSpace(observation.Status))
	observation.Currency = strings.ToUpper(strings.TrimSpace(observation.Currency))
	if (observation.Status != "paid" && observation.Status != "refunded") || observation.GatewayOrderNo != order.GatewayOrderNo ||
		!strings.EqualFold(observation.Channel, order.Channel) || order.ChannelAccountID <= 0 ||
		observation.ChannelAccountID != order.ChannelAccountID || observation.ChannelTradeNo == "" ||
		observation.Amount != order.Amount || !strings.EqualFold(observation.Currency, order.Currency) {
		if err := s.recordUnverifiedClosedPayment(ctx, order, observation); err != nil {
			return nil, err
		}
		return nil, ErrClosedPaymentNotVerified
	}
	if observation.Snapshot == nil {
		observation.Snapshot = map[string]any{}
	}
	identityKey := discrepancyIdentity(order.ChannelAccountID, observation.ChannelTradeNo)
	channel := observation.Channel
	channelAccountID := observation.ChannelAccountID
	channelTradeNo := observation.ChannelTradeNo
	currency := observation.Currency
	var amount *int64
	if observation.Amount > 0 {
		amount = &observation.Amount
	}
	return s.reconciliations.RecordDiscrepancy(ctx, reconciliationrepo.DiscrepancyInput{
		PaymentOrderID: order.ID, GatewayOrderNo: order.GatewayOrderNo,
		IdentityKey: identityKey, Channel: &channel, ChannelAccountID: &channelAccountID,
		ChannelTradeNo: &channelTradeNo, Kind: DiscrepancyClosedButPaid,
		Source: normalizeDiscrepancySource(observation.Source), LocalOrderStatus: order.Status,
		ProviderStatus: observation.Status, ObservedAt: s.now(), ProviderPaidAt: observation.ProviderPaidAt,
		ReportedAmount: amount, ReportedCurrency: &currency, ProviderSnapshot: observation.Snapshot,
	})
}

func (s Service) recordUnverifiedClosedPayment(ctx context.Context, order *ent.PaymentOrder, observation ClosedPaymentObservation) error {
	if observation.Status != "paid" && observation.Status != "refunded" {
		return nil
	}
	const kind = "closed_payment_unverified"
	identity := fmt.Sprintf("order:%d:%s", order.ID, kind)
	var accountID *int
	var tradeNo *string
	if observation.ChannelAccountID > 0 {
		accountID = &observation.ChannelAccountID
	}
	if observation.ChannelTradeNo != "" {
		tradeNo = &observation.ChannelTradeNo
	}
	if accountID != nil && tradeNo != nil {
		identity = fmt.Sprintf("account:%d:trade:%s:%s", *accountID, *tradeNo, kind)
	}
	_, err := s.reconciliations.RecordDiscrepancy(ctx, reconciliationrepo.DiscrepancyInput{
		PaymentOrderID: order.ID, GatewayOrderNo: order.GatewayOrderNo, IdentityKey: identity,
		Channel: &observation.Channel, ChannelAccountID: accountID, ChannelTradeNo: tradeNo,
		Kind: kind, Source: normalizeDiscrepancySource(observation.Source), LocalOrderStatus: order.Status, ProviderStatus: observation.Status,
		ObservedAt: s.now(), ProviderPaidAt: observation.ProviderPaidAt, ReportedAmount: &observation.Amount, ReportedCurrency: &observation.Currency,
		ProviderSnapshot: map[string]any{"observed_gateway_order_no": observation.GatewayOrderNo, "validation_error": ErrClosedPaymentNotVerified.Error(), "provider_snapshot": observation.Snapshot},
	})
	return err
}

func discrepancyIdentity(accountID int, tradeNo string) string {
	return fmt.Sprintf("account:%d:trade:%s:%s", accountID, tradeNo, DiscrepancyClosedButPaid)
}

func normalizeDiscrepancySource(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "notify", "query", "bill":
		return strings.ToLower(strings.TrimSpace(source))
	default:
		return "query"
	}
}

func (s Service) ProcessCloseCheck(ctx context.Context, id int) (*ent.PaymentCloseCheck, error) {
	now := s.now()
	check, claimed, err := s.reconciliations.ClaimCloseCheck(ctx, id, now)
	if err != nil {
		return nil, err
	}
	if !claimed {
		return s.reconciliations.FindCloseCheckByID(ctx, id)
	}
	order, err := s.client.PaymentOrder.Get(ctx, check.PaymentOrderID)
	if err != nil {
		return s.completeCloseCheck(ctx, check, "manual_required", "", err.Error(), nil, nil)
	}
	if order.Status != "closed" {
		return s.completeCloseCheck(ctx, check, "resolved", order.Status, "", map[string]any{"local_status": order.Status}, &now)
	}
	if s.payments == nil || order.ChannelAccountID <= 0 || strings.TrimSpace(order.Channel) == "" ||
		(strings.EqualFold(order.Channel, "paypal") && strings.TrimSpace(order.ProviderOrderNo) == "") {
		return s.completeCloseCheck(ctx, check, "manual_required", "", "provider query identifiers are unavailable", nil, nil)
	}
	if s.closeQueryLimiter != nil {
		allowed, err := s.closeQueryLimiter.AllowCloseQuery(ctx, order.ChannelAccountID)
		if err != nil || !allowed {
			return s.deferCloseCheck(ctx, check, now, "channel account close-check quota unavailable")
		}
	}
	queryCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	result, err := s.payments.QueryPayment(queryCtx, paymentsvc.QueryPaymentInput{Order: order})
	cancel()
	if err != nil {
		return s.rescheduleCloseCheck(ctx, check, "", map[string]any{}, err.Error())
	}
	if result == nil {
		return s.rescheduleCloseCheck(ctx, check, "", map[string]any{}, "provider returned an empty query result")
	}
	providerStatus := strings.ToLower(strings.TrimSpace(result.Status))
	snapshot := result.Raw
	if snapshot == nil {
		snapshot = map[string]any{}
	}
	switch providerStatus {
	case "paid", "refunded":
		_, err := s.RecordClosedPaymentDiscrepancy(ctx, order, ClosedPaymentObservation{
			Channel: result.Channel, ChannelAccountID: result.ChannelAccountID,
			GatewayOrderNo: result.GatewayOrderNo, ChannelTradeNo: result.ChannelTradeNo,
			Status: providerStatus, Amount: result.Amount, Currency: result.Currency, ProviderPaidAt: result.ProviderPaidAt,
			Source: "query", Snapshot: snapshot,
		})
		if errors.Is(err, ErrClosedPaymentNotVerified) {
			return s.completeCloseCheck(ctx, check, "manual_required", providerStatus, err.Error(), snapshot, nil)
		}
		if err != nil {
			return nil, err
		}
		return s.completeCloseCheck(ctx, check, "resolved", providerStatus, "", snapshot, &now)
	case "failed", "closed":
		if result.GatewayOrderNo != order.GatewayOrderNo || !strings.EqualFold(result.Channel, order.Channel) || result.ChannelAccountID != order.ChannelAccountID {
			return s.completeCloseCheck(ctx, check, "manual_required", providerStatus, ErrClosedPaymentNotVerified.Error(), snapshot, nil)
		}
		return s.completeCloseCheck(ctx, check, "resolved", providerStatus, "", snapshot, &now)
	case "pending":
		return s.rescheduleCloseCheck(ctx, check, providerStatus, snapshot, "")
	default:
		return s.rescheduleCloseCheck(ctx, check, providerStatus, snapshot, "unknown provider payment status")
	}
}

func (s Service) deferCloseCheck(ctx context.Context, check *ent.PaymentCloseCheck, now time.Time, reason string) (*ent.PaymentCloseCheck, error) {
	next := now.Add(time.Minute)
	return s.reconciliations.CompleteCloseCheck(ctx, check.ID, reconciliationrepo.CompleteCloseCheckInput{
		Status: "pending", AttemptCount: check.AttemptCount, NextAttemptAt: &next, ClaimedAt: *check.LastAttemptAt,
		LastError: reason, LastProviderStatus: check.LastProviderStatus, ProviderSnapshot: check.ProviderSnapshot,
	})
}

func (s Service) ScanDueCloseChecks(ctx context.Context, limit int) (int, error) {
	now := s.now()
	if _, err := s.reconciliations.RecoverStaleCloseChecks(ctx, now.Add(-5*time.Minute), now); err != nil {
		return 0, err
	}
	orders, err := s.reconciliations.ListUncheckedClosedOrders(ctx, now.AddDate(0, 0, -30), limit)
	if err != nil {
		return 0, err
	}
	for _, order := range orders {
		if _, err := s.EnsureCloseCheck(ctx, order, "historical"); err != nil {
			return 0, err
		}
	}
	checks, err := s.reconciliations.ListDueCloseChecks(ctx, now, limit)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, check := range checks {
		if s.closeEnqueuer != nil {
			if err := s.closeEnqueuer.EnqueuePaymentCloseCheck(ctx, check.ID); err != nil {
				return count, err
			}
		} else if _, err := s.ProcessCloseCheck(ctx, check.ID); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func (s Service) completeCloseCheck(ctx context.Context, check *ent.PaymentCloseCheck, status, providerStatus, lastError string, snapshot map[string]any, resolvedAt *time.Time) (*ent.PaymentCloseCheck, error) {
	if snapshot == nil {
		snapshot = map[string]any{}
	}
	return s.reconciliations.CompleteCloseCheck(ctx, check.ID, reconciliationrepo.CompleteCloseCheckInput{
		Status: status, AttemptCount: check.AttemptCount + 1, ClaimedAt: *check.LastAttemptAt,
		LastProviderStatus: providerStatus, LastError: lastError, ProviderSnapshot: snapshot,
		ResolvedAt: resolvedAt,
	})
}

func (s Service) rescheduleCloseCheck(ctx context.Context, check *ent.PaymentCloseCheck, providerStatus string, snapshot map[string]any, lastError string) (*ent.PaymentCloseCheck, error) {
	attempts := check.AttemptCount + 1
	var next *time.Time
	status := "pending"
	if attempts == 1 {
		value := s.now().Add(closeCheckSecondDelay)
		next = &value
	} else if attempts == 2 {
		value := s.now().Add(closeCheckFinalDelay)
		next = &value
	} else {
		status = "manual_required"
	}
	if snapshot == nil {
		snapshot = map[string]any{}
	}
	return s.reconciliations.CompleteCloseCheck(ctx, check.ID, reconciliationrepo.CompleteCloseCheckInput{
		Status: status, AttemptCount: attempts, NextAttemptAt: next, ClaimedAt: *check.LastAttemptAt,
		LastProviderStatus: providerStatus, LastError: lastError, ProviderSnapshot: snapshot,
	})
}

func (s Service) EnsureForOrder(ctx context.Context, order *ent.PaymentOrder) (*ent.PaymentReconciliation, error) {
	if order == nil || order.Status != "pending" || strings.TrimSpace(order.Channel) == "" || order.ChannelAccountID <= 0 || strings.TrimSpace(order.ProviderOrderNo) == "" {
		return nil, ErrOrderNotEligible
	}
	next := s.now().Add(2 * time.Minute)
	if order.ExpiresAt != nil && order.ExpiresAt.Before(next) {
		next = *order.ExpiresAt
	}
	return s.reconciliations.EnsureForOrder(ctx, order, next)
}

func (s Service) RequestForOrder(ctx context.Context, order *ent.PaymentOrder) (*ent.PaymentReconciliation, error) {
	if order == nil {
		return nil, ErrOrderNotEligible
	}
	if order.Status != "pending" {
		item, err := s.reconciliations.FindByOrderID(ctx, order.ID)
		if ent.IsNotFound(err) {
			return nil, nil
		}
		return item, err
	}
	item, err := s.EnsureForOrder(ctx, order)
	if err != nil {
		return nil, err
	}
	if item.Status != "pending" {
		return item, nil
	}
	requestedAt := s.now()
	item, changed, err := s.reconciliations.RequestActiveQuery(ctx, item.ID, requestedAt)
	if err != nil {
		return nil, err
	}
	if changed && s.enqueuer != nil {
		if err := s.enqueuer.EnqueuePaymentReconciliation(ctx, item.ID); err != nil {
			_ = s.reconciliations.ReleaseActiveQueryRequest(ctx, item.ID, requestedAt)
			return nil, err
		}
	}
	return item, nil
}

func (s Service) Process(ctx context.Context, id int) (*ent.PaymentReconciliation, error) {
	now := s.now()
	reconciliation, claimToken, claimed, err := s.reconciliations.Claim(ctx, id, now)
	if err != nil {
		return nil, err
	}
	if !claimed {
		return s.reconciliations.FindByID(ctx, id)
	}
	order, err := s.orders.FindOrder(ctx, reconciliation.PaymentOrderID)
	if err != nil {
		return s.recordFailure(ctx, reconciliation, claimToken, "", nil, err)
	}
	if order.Status != "pending" {
		return s.resolve(ctx, reconciliation, claimToken, order.Status, nil)
	}
	if s.payments == nil {
		return s.recordFailure(ctx, reconciliation, claimToken, "", nil, paymentsvc.ErrQueryUnsupported)
	}
	queryContext, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	result, err := s.payments.QueryPayment(queryContext, paymentsvc.QueryPaymentInput{Order: order})
	if err != nil {
		return s.recordFailure(ctx, reconciliation, claimToken, "", nil, err)
	}
	providerStatus := strings.ToLower(strings.TrimSpace(result.Status))
	snapshot := result.Raw
	if snapshot == nil {
		snapshot = map[string]any{}
	}
	switch providerStatus {
	case "paid", "failed", "closed":
		if _, err := s.orders.ApplyPaymentResult(ctx, order.ID, ordersvc.PaymentResultInput{
			Channel: result.Channel, ChannelAccountID: result.ChannelAccountID,
			ChannelTradeNo: result.ChannelTradeNo, Status: providerStatus,
			Amount: result.Amount, Currency: result.Currency, FailureReason: result.FailureReason,
		}); err != nil {
			if providerStatus == "paid" && errors.Is(err, ordersvc.ErrOrderCannotBePaid) {
				current, findErr := s.orders.FindOrder(ctx, order.ID)
				if findErr != nil {
					return s.recordFailure(ctx, reconciliation, claimToken, providerStatus, snapshot, findErr)
				}
				if current.Status == "closed" {
					_, discrepancyErr := s.RecordClosedPaymentDiscrepancy(ctx, current, ClosedPaymentObservation{
						Channel: result.Channel, ChannelAccountID: result.ChannelAccountID,
						GatewayOrderNo: result.GatewayOrderNo, ChannelTradeNo: result.ChannelTradeNo,
						Status: providerStatus, Amount: result.Amount, Currency: result.Currency, ProviderPaidAt: result.ProviderPaidAt,
						Source: "query", Snapshot: snapshot,
					})
					if discrepancyErr == nil {
						return s.resolve(ctx, reconciliation, claimToken, providerStatus, snapshot)
					}
					return s.recordFailure(ctx, reconciliation, claimToken, providerStatus, snapshot, discrepancyErr)
				}
			}
			return s.recordFailure(ctx, reconciliation, claimToken, providerStatus, snapshot, err)
		}
		return s.resolve(ctx, reconciliation, claimToken, providerStatus, snapshot)
	default:
		if order.ExpiresAt != nil && !order.ExpiresAt.After(now) {
			closeErr := s.payments.ClosePayment(ctx, paymentsvc.ClosePaymentInput{Order: order})
			if closeErr != nil && !(errors.Is(closeErr, paymentsvc.ErrCloseUnsupported) && strings.EqualFold(order.Channel, "paypal")) {
				return s.recordFailure(ctx, reconciliation, claimToken, providerStatus, snapshot, closeErr)
			}
			closed, err := s.orders.CloseExpiredPendingOrder(ctx, order.ID)
			if err != nil {
				return s.recordFailure(ctx, reconciliation, claimToken, providerStatus, snapshot, err)
			}
			if closed {
				return s.resolve(ctx, reconciliation, claimToken, "closed", snapshot)
			}
		}
		return s.reschedule(ctx, reconciliation, claimToken, providerStatus, snapshot, "")
	}
}

func (s Service) Retry(ctx context.Context, id int) (*ent.PaymentReconciliation, error) {
	item, err := s.reconciliations.ResetForRetry(ctx, id, s.now())
	if err != nil {
		return nil, err
	}
	if s.enqueuer != nil {
		if err := s.enqueuer.EnqueuePaymentReconciliation(ctx, item.ID); err != nil {
			return nil, err
		}
	}
	return item, nil
}

func (s Service) Get(ctx context.Context, id int) (*ent.PaymentReconciliation, error) {
	return s.reconciliations.FindByID(ctx, id)
}

func (s Service) List(ctx context.Context, input ListInput) (*ListResult, error) {
	repoInput := reconciliationrepo.ListInput{Status: strings.ToLower(strings.TrimSpace(input.Status)), Channel: strings.ToLower(strings.TrimSpace(input.Channel)), GatewayOrderNo: strings.TrimSpace(input.GatewayOrderNo), Page: input.Page, PageSize: input.PageSize}
	items, total, err := s.reconciliations.List(ctx, repoInput)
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

func (s Service) ListDiscrepancies(ctx context.Context, input DiscrepancyListInput) (*DiscrepancyListResult, error) {
	items, total, err := s.reconciliations.ListDiscrepancies(ctx, reconciliationrepo.DiscrepancyListInput{
		Status: strings.ToLower(strings.TrimSpace(input.Status)), Kind: strings.TrimSpace(input.Kind), Channel: strings.ToLower(strings.TrimSpace(input.Channel)), GatewayOrderNo: strings.TrimSpace(input.GatewayOrderNo), Page: input.Page, PageSize: input.PageSize,
	})
	if err != nil {
		return nil, err
	}
	page, size := input.Page, input.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	return &DiscrepancyListResult{Items: items, Total: total, Page: page, PageSize: size}, nil
}

func (s Service) GetDiscrepancy(ctx context.Context, id int) (*ent.PaymentDiscrepancy, error) {
	return s.reconciliations.FindDiscrepancyByID(ctx, id)
}

func (s Service) ListCloseChecks(ctx context.Context, input CloseCheckListInput) (*CloseCheckListResult, error) {
	input.Status = strings.ToLower(strings.TrimSpace(input.Status))
	input.Channel = strings.ToLower(strings.TrimSpace(input.Channel))
	input.GatewayOrderNo = strings.TrimSpace(input.GatewayOrderNo)
	input.Page = max(input.Page, 1)
	if input.PageSize < 1 {
		input.PageSize = 20
	}
	input.PageSize = min(input.PageSize, 100)
	items, total, err := s.reconciliations.ListCloseChecks(ctx, input)
	if err != nil {
		return nil, err
	}
	return &CloseCheckListResult{Items: items, Total: total, Page: input.Page, PageSize: input.PageSize}, nil
}

func (s Service) ScanDue(ctx context.Context, limit int) (int, error) {
	now := s.now()
	if _, err := s.reconciliations.RecoverStale(ctx, now.Add(-5*time.Minute)); err != nil {
		return 0, err
	}
	orders, err := s.reconciliations.ListEligibleOrders(ctx, limit)
	if err != nil {
		return 0, err
	}
	for _, order := range orders {
		if _, err := s.EnsureForOrder(ctx, order); err != nil && !errors.Is(err, ErrOrderNotEligible) {
			return 0, err
		}
	}
	items, err := s.reconciliations.ListDue(ctx, now, limit)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, item := range items {
		if s.enqueuer != nil {
			if err := s.enqueuer.EnqueuePaymentReconciliation(ctx, item.ID); err != nil {
				return count, err
			}
		} else if _, err := s.Process(ctx, item.ID); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func (s Service) resolve(ctx context.Context, item *ent.PaymentReconciliation, claimToken, providerStatus string, snapshot map[string]any) (*ent.PaymentReconciliation, error) {
	now := s.now()
	if snapshot == nil {
		snapshot = map[string]any{}
	}
	return s.reconciliations.CompleteAttempt(ctx, item.ID, reconciliationrepo.CompleteAttemptInput{
		ClaimToken: claimToken, Status: "resolved", AttemptCount: item.AttemptCount + 1,
		LastProviderStatus: providerStatus, ProviderSnapshot: snapshot, ResolvedAt: &now,
	})
}

func (s Service) recordFailure(ctx context.Context, item *ent.PaymentReconciliation, claimToken, providerStatus string, snapshot map[string]any, failure error) (*ent.PaymentReconciliation, error) {
	message := ""
	if failure != nil {
		message = failure.Error()
	}
	return s.reschedule(ctx, item, claimToken, providerStatus, snapshot, message)
}

func (s Service) reschedule(ctx context.Context, item *ent.PaymentReconciliation, claimToken, providerStatus string, snapshot map[string]any, lastError string) (*ent.PaymentReconciliation, error) {
	attempts := item.AttemptCount + 1
	status := "pending"
	var next *time.Time
	if attempts >= maxAttempts {
		status = "manual_required"
	} else {
		value := s.now().Add(retryDelay(attempts))
		next = &value
	}
	if snapshot == nil {
		snapshot = map[string]any{}
	}
	return s.reconciliations.CompleteAttempt(ctx, item.ID, reconciliationrepo.CompleteAttemptInput{
		ClaimToken: claimToken, Status: status, AttemptCount: attempts, NextAttemptAt: next,
		LastProviderStatus: providerStatus, LastError: lastError, ProviderSnapshot: snapshot,
	})
}

func retryDelay(attempt int) time.Duration {
	delays := []time.Duration{2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 6 * time.Hour, 24 * time.Hour}
	if attempt < 1 {
		attempt = 1
	}
	if attempt > len(delays) {
		attempt = len(delays)
	}
	return delays[attempt-1]
}
