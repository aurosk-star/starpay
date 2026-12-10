package repository

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"

	"payment-gateway/ent"
	"payment-gateway/ent/paymentclosecheck"
	"payment-gateway/ent/paymentdiscrepancy"
	"payment-gateway/ent/paymentdiscrepancyaction"
	"payment-gateway/ent/paymentorder"
	"payment-gateway/ent/paymentreconciliation"
)

type Repository struct {
	client *ent.Client
}

var ErrDiscrepancyConflict = errors.New("payment discrepancy version or status changed")
var ErrClaimConflict = errors.New("payment reconciliation claim is no longer active")

type CloseCheckInput struct {
	Order         *ent.PaymentOrder
	CloseSource   string
	NextAttemptAt time.Time
}

type CompleteCloseCheckInput struct {
	Status             string
	AttemptCount       int
	NextAttemptAt      *time.Time
	ClaimedAt          time.Time
	LastProviderStatus string
	LastError          string
	ProviderSnapshot   map[string]any
	ResolvedAt         *time.Time
}

type DiscrepancyInput struct {
	PaymentOrderID   int
	GatewayOrderNo   string
	IdentityKey      string
	Channel          *string
	ChannelAccountID *int
	ChannelTradeNo   *string
	Kind             string
	Source           string
	LocalOrderStatus string
	ProviderStatus   string
	ObservedAt       time.Time
	ProviderPaidAt   *time.Time
	ReportedAmount   *int64
	ReportedCurrency *string
	ProviderSnapshot map[string]any
}

type DiscrepancyListInput struct {
	Status         string
	Kind           string
	Channel        string
	GatewayOrderNo string
	Page           int
	PageSize       int
}

type CloseCheckListInput struct {
	Status           string
	Channel          string
	ChannelAccountID int
	GatewayOrderNo   string
	Page             int
	PageSize         int
}

type DiscrepancyActionInput struct {
	DiscrepancyID        int
	OperationID          string
	OperatorID           int
	Action               string
	Reason               string
	MerchantConfirmation bool
	RefundNo             string
	ChannelRefundNo      string
	Evidence             map[string]any
	ResolutionPath       string
}

func New(client *ent.Client) Repository {
	return Repository{client: client}
}

func (r Repository) WithClient(client *ent.Client) Repository {
	return Repository{client: client}
}

func (r Repository) FindCloseCheckByOrderID(ctx context.Context, orderID int) (*ent.PaymentCloseCheck, error) {
	return r.client.PaymentCloseCheck.Query().Where(paymentclosecheck.PaymentOrderID(orderID)).Only(ctx)
}

func (r Repository) EnsureCloseCheck(ctx context.Context, input CloseCheckInput) (*ent.PaymentCloseCheck, error) {
	if check, err := r.FindCloseCheckByOrderID(ctx, input.Order.ID); err == nil {
		return check, nil
	} else if !ent.IsNotFound(err) {
		return nil, err
	}
	create := r.client.PaymentCloseCheck.Create().
		SetPaymentOrderID(input.Order.ID).
		SetGatewayOrderNo(input.Order.GatewayOrderNo).
		SetCloseSource(input.CloseSource).
		SetStatus("pending").
		SetAttemptCount(0).
		SetNextAttemptAt(input.NextAttemptAt).
		SetProviderSnapshot(map[string]any{})
	if input.Order.Channel != "" {
		create.SetChannel(input.Order.Channel)
	}
	if input.Order.ChannelAccountID > 0 {
		create.SetChannelAccountID(input.Order.ChannelAccountID)
	}
	created, err := create.Save(ctx)
	if err == nil {
		return created, nil
	}
	if existing, findErr := r.FindCloseCheckByOrderID(ctx, input.Order.ID); findErr == nil {
		return existing, nil
	}
	return nil, err
}

func (r Repository) FindCloseCheckByID(ctx context.Context, id int) (*ent.PaymentCloseCheck, error) {
	return r.client.PaymentCloseCheck.Get(ctx, id)
}

func (r Repository) ListCloseChecks(ctx context.Context, input CloseCheckListInput) ([]*ent.PaymentCloseCheck, int, error) {
	query := r.client.PaymentCloseCheck.Query()
	if input.Status != "" {
		query.Where(paymentclosecheck.Status(input.Status))
	}
	if input.Channel != "" {
		query.Where(paymentclosecheck.Channel(input.Channel))
	}
	if input.ChannelAccountID > 0 {
		query.Where(paymentclosecheck.ChannelAccountID(input.ChannelAccountID))
	}
	if input.GatewayOrderNo != "" {
		query.Where(paymentclosecheck.GatewayOrderNoContains(input.GatewayOrderNo))
	}
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	if input.Page-1 > total/input.PageSize {
		return []*ent.PaymentCloseCheck{}, total, nil
	}
	items, err := query.Order(ent.Desc(paymentclosecheck.FieldUpdatedAt, paymentclosecheck.FieldID)).
		Offset((input.Page - 1) * input.PageSize).Limit(input.PageSize).All(ctx)
	return items, total, err
}

func (r Repository) ListDueCloseChecks(ctx context.Context, now time.Time, limit int) ([]*ent.PaymentCloseCheck, error) {
	if limit < 1 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	return r.client.PaymentCloseCheck.Query().
		Where(paymentclosecheck.Status("pending"), paymentclosecheck.NextAttemptAtNotNil(), paymentclosecheck.NextAttemptAtLTE(now)).
		Order(ent.Asc(paymentclosecheck.FieldNextAttemptAt)).
		Limit(limit).
		All(ctx)
}

func (r Repository) ListUncheckedClosedOrders(ctx context.Context, since time.Time, limit int) ([]*ent.PaymentOrder, error) {
	if limit < 1 || limit > 500 {
		limit = 100
	}
	return r.client.PaymentOrder.Query().
		Where(paymentorder.Status("closed"), paymentorder.ClosedAtGTE(since), func(selector *sql.Selector) {
			checks := sql.Table(paymentclosecheck.Table)
			selector.Where(sql.NotExists(selector.New().Select(checks.C(paymentclosecheck.FieldID)).From(checks).
				Where(sql.ColumnsEQ(checks.C(paymentclosecheck.FieldPaymentOrderID), selector.C(paymentorder.FieldID)))))
		}).Order(ent.Asc(paymentorder.FieldClosedAt, paymentorder.FieldID)).Limit(limit).All(ctx)
}

func (r Repository) ClaimCloseCheck(ctx context.Context, id int, now time.Time) (*ent.PaymentCloseCheck, bool, error) {
	affected, err := r.client.PaymentCloseCheck.Update().
		Where(
			paymentclosecheck.ID(id),
			paymentclosecheck.Status("pending"),
			paymentclosecheck.NextAttemptAtNotNil(),
			paymentclosecheck.NextAttemptAtLTE(now),
		).
		SetStatus("processing").
		SetLastAttemptAt(now).
		Save(ctx)
	if err != nil || affected == 0 {
		return nil, false, err
	}
	check, err := r.FindCloseCheckByID(ctx, id)
	return check, true, err
}

func (r Repository) RecoverStaleCloseChecks(ctx context.Context, cutoff, nextAttemptAt time.Time) (int, error) {
	return r.client.PaymentCloseCheck.Update().
		Where(
			paymentclosecheck.Status("processing"),
			paymentclosecheck.LastAttemptAtNotNil(),
			paymentclosecheck.LastAttemptAtLTE(cutoff),
		).
		SetStatus("pending").
		SetNextAttemptAt(nextAttemptAt).
		Save(ctx)
}

func (r Repository) CompleteCloseCheck(ctx context.Context, id int, input CompleteCloseCheckInput) (*ent.PaymentCloseCheck, error) {
	update := r.client.PaymentCloseCheck.Update().
		Where(paymentclosecheck.ID(id), paymentclosecheck.Status("processing"), paymentclosecheck.LastAttemptAtEQ(input.ClaimedAt)).
		SetStatus(input.Status).
		SetAttemptCount(input.AttemptCount).
		SetProviderSnapshot(input.ProviderSnapshot)
	if input.NextAttemptAt == nil {
		update.ClearNextAttemptAt()
	} else {
		update.SetNextAttemptAt(*input.NextAttemptAt)
	}
	if input.LastProviderStatus == "" {
		update.ClearLastProviderStatus()
	} else {
		update.SetLastProviderStatus(input.LastProviderStatus)
	}
	if input.LastError == "" {
		update.ClearLastError()
	} else {
		update.SetLastError(input.LastError)
	}
	if input.ResolvedAt == nil {
		update.ClearResolvedAt()
	} else {
		update.SetResolvedAt(*input.ResolvedAt)
	}
	if _, err := update.Save(ctx); err != nil {
		return nil, err
	}
	return r.FindCloseCheckByID(ctx, id)
}

func (r Repository) RecordDiscrepancy(ctx context.Context, input DiscrepancyInput) (*ent.PaymentDiscrepancy, error) {
	find := func() (*ent.PaymentDiscrepancy, error) {
		existing, err := r.client.PaymentDiscrepancy.Query().Where(paymentdiscrepancy.IdentityKey(input.IdentityKey)).Only(ctx)
		if err == nil && (existing.PaymentOrderID != input.PaymentOrderID || existing.GatewayOrderNo != input.GatewayOrderNo) {
			return nil, ErrDiscrepancyConflict
		}
		return existing, err
	}
	if existing, err := find(); !ent.IsNotFound(err) {
		if err == nil && existing.Source == "bill" && input.Source == "bill" {
			update := r.client.PaymentDiscrepancy.UpdateOne(existing).
				SetKind(input.Kind).
				SetSource(input.Source).
				SetLocalOrderStatus(input.LocalOrderStatus).
				SetProviderStatus(input.ProviderStatus).
				SetObservedAt(input.ObservedAt).
				SetProviderSnapshot(input.ProviderSnapshot)
			if input.ProviderPaidAt == nil {
				update.ClearProviderPaidAt()
			} else {
				update.SetProviderPaidAt(*input.ProviderPaidAt)
			}
			if input.ReportedAmount == nil {
				update.ClearReportedAmount()
			} else {
				update.SetReportedAmount(*input.ReportedAmount)
			}
			if input.ReportedCurrency == nil {
				update.ClearReportedCurrency()
			} else {
				update.SetReportedCurrency(*input.ReportedCurrency)
			}
			return update.Save(ctx)
		}
		return existing, err
	}
	create := r.client.PaymentDiscrepancy.Create().
		SetPaymentOrderID(input.PaymentOrderID).
		SetGatewayOrderNo(input.GatewayOrderNo).
		SetIdentityKey(input.IdentityKey).
		SetKind(input.Kind).
		SetStatus("open").
		SetSource(input.Source).
		SetLocalOrderStatus(input.LocalOrderStatus).
		SetProviderStatus(input.ProviderStatus).
		SetObservedAt(input.ObservedAt).
		SetProviderSnapshot(input.ProviderSnapshot)
	if input.Channel != nil {
		create.SetChannel(*input.Channel)
	}
	if input.ChannelAccountID != nil {
		create.SetChannelAccountID(*input.ChannelAccountID)
	}
	if input.ChannelTradeNo != nil {
		create.SetChannelTradeNo(*input.ChannelTradeNo)
	}
	if input.ProviderPaidAt != nil {
		create.SetProviderPaidAt(*input.ProviderPaidAt)
	}
	if input.ReportedAmount != nil {
		create.SetReportedAmount(*input.ReportedAmount)
	}
	if input.ReportedCurrency != nil {
		create.SetReportedCurrency(*input.ReportedCurrency)
	}
	created, err := create.Save(ctx)
	if err == nil {
		return created, nil
	}
	if ent.IsConstraintError(err) {
		if existing, findErr := find(); findErr == nil || errors.Is(findErr, ErrDiscrepancyConflict) {
			return existing, findErr
		}
	}
	return nil, err
}

func (r Repository) ListDiscrepancies(ctx context.Context, input DiscrepancyListInput) ([]*ent.PaymentDiscrepancy, int, error) {
	query := r.client.PaymentDiscrepancy.Query()
	if input.Status != "" {
		query.Where(paymentdiscrepancy.Status(input.Status))
	}
	if input.Kind != "" {
		query.Where(paymentdiscrepancy.Kind(input.Kind))
	}
	if input.Channel != "" {
		query.Where(paymentdiscrepancy.Channel(input.Channel))
	}
	if input.GatewayOrderNo != "" {
		query.Where(paymentdiscrepancy.GatewayOrderNoContains(input.GatewayOrderNo))
	}
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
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
	if page-1 > total/size {
		return []*ent.PaymentDiscrepancy{}, total, nil
	}
	items, err := query.Order(ent.Desc(paymentdiscrepancy.FieldObservedAt, paymentdiscrepancy.FieldID)).Offset((page - 1) * size).Limit(size).All(ctx)
	return items, total, err
}

func (r Repository) FindDiscrepancyByID(ctx context.Context, id int) (*ent.PaymentDiscrepancy, error) {
	return r.client.PaymentDiscrepancy.Get(ctx, id)
}

func (r Repository) HasCompetingDiscrepancy(ctx context.Context, orderID, discrepancyID int) (bool, error) {
	return r.client.PaymentDiscrepancy.Query().Where(
		paymentdiscrepancy.PaymentOrderID(orderID), paymentdiscrepancy.IDNEQ(discrepancyID),
		paymentdiscrepancy.Or(paymentdiscrepancy.StatusIn("open", "processing"), paymentdiscrepancy.ResolutionPath("refund")),
	).Exist(ctx)
}

func (r Repository) ListDiscrepancyActions(ctx context.Context, discrepancyID int) ([]*ent.PaymentDiscrepancyAction, error) {
	return r.client.PaymentDiscrepancyAction.Query().Where(paymentdiscrepancyaction.PaymentDiscrepancyID(discrepancyID)).Order(ent.Asc(paymentdiscrepancyaction.FieldCreatedAt)).All(ctx)
}

func (r Repository) FindDiscrepancyAction(ctx context.Context, discrepancyID int, operationID string) (*ent.PaymentDiscrepancyAction, error) {
	return r.client.PaymentDiscrepancyAction.Query().Where(paymentdiscrepancyaction.PaymentDiscrepancyID(discrepancyID), paymentdiscrepancyaction.OperationID(operationID)).Only(ctx)
}

func (r Repository) ApplyDiscrepancyAction(ctx context.Context, input DiscrepancyActionInput, fromStatus, toStatus string, fromVersion int) (*ent.PaymentDiscrepancy, *ent.PaymentDiscrepancyAction, error) {
	update := r.client.PaymentDiscrepancy.Update().
		Where(paymentdiscrepancy.ID(input.DiscrepancyID), paymentdiscrepancy.Version(fromVersion), paymentdiscrepancy.Status(fromStatus)).
		SetStatus(toStatus).SetVersion(fromVersion + 1)
	if input.ResolutionPath != "" {
		update.SetResolutionPath(input.ResolutionPath).SetClaimedBy(input.OperatorID)
	}
	if input.RefundNo != "" {
		update.SetRefundNo(input.RefundNo)
	}
	if input.ChannelRefundNo != "" {
		update.SetChannelRefundNo(input.ChannelRefundNo)
	}
	affected, err := update.Save(ctx)
	if err != nil || affected == 0 {
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, ErrDiscrepancyConflict
	}
	action, err := r.client.PaymentDiscrepancyAction.Create().SetPaymentDiscrepancyID(input.DiscrepancyID).SetOperationID(input.OperationID).SetOperatorID(input.OperatorID).SetAction(input.Action).SetReason(input.Reason).SetMerchantConfirmation(input.MerchantConfirmation).SetFromStatus(fromStatus).SetToStatus(toStatus).SetFromVersion(fromVersion).SetToVersion(fromVersion + 1).SetEvidence(input.Evidence).SetNillableRefundNo(nonEmptyString(input.RefundNo)).SetNillableChannelRefundNo(nonEmptyString(input.ChannelRefundNo)).Save(ctx)
	if err != nil {
		return nil, nil, err
	}
	item, err := r.FindDiscrepancyByID(ctx, input.DiscrepancyID)
	return item, action, err
}

func nonEmptyString(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	value = strings.TrimSpace(value)
	return &value
}

func (r Repository) FindByID(ctx context.Context, id int) (*ent.PaymentReconciliation, error) {
	return r.client.PaymentReconciliation.Get(ctx, id)
}

func (r Repository) FindByOrderID(ctx context.Context, orderID int) (*ent.PaymentReconciliation, error) {
	return r.client.PaymentReconciliation.Query().Where(paymentreconciliation.PaymentOrderID(orderID)).Only(ctx)
}

func (r Repository) EnsureForOrder(ctx context.Context, order *ent.PaymentOrder, next time.Time) (*ent.PaymentReconciliation, error) {
	if existing, err := r.FindByOrderID(ctx, order.ID); err == nil {
		return existing, nil
	} else if !ent.IsNotFound(err) {
		return nil, err
	}
	created, err := r.client.PaymentReconciliation.Create().
		SetPaymentOrderID(order.ID).
		SetGatewayOrderNo(order.GatewayOrderNo).
		SetChannel(order.Channel).
		SetChannelAccountID(order.ChannelAccountID).
		SetStatus("pending").
		SetNextAttemptAt(next).
		SetProviderSnapshot(map[string]any{}).
		Save(ctx)
	if err == nil {
		return created, nil
	}
	if existing, findErr := r.FindByOrderID(ctx, order.ID); findErr == nil {
		return existing, nil
	}
	return nil, err
}

func (r Repository) Claim(ctx context.Context, id int, now time.Time) (*ent.PaymentReconciliation, string, bool, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, "", false, err
	}
	token := hex.EncodeToString(raw[:])
	affected, err := r.client.PaymentReconciliation.Update().
		Where(paymentreconciliation.ID(id), paymentreconciliation.Status("pending")).
		SetStatus("processing").
		SetLastAttemptAt(now).
		SetClaimToken(token).
		Save(ctx)
	if err != nil || affected == 0 {
		return nil, "", false, err
	}
	item, err := r.FindByID(ctx, id)
	return item, token, true, err
}

type CompleteAttemptInput struct {
	ClaimToken         string
	Status             string
	AttemptCount       int
	NextAttemptAt      *time.Time
	LastProviderStatus string
	LastError          string
	ProviderSnapshot   map[string]any
	ResolvedAt         *time.Time
}

type ListInput struct {
	Status         string
	Channel        string
	GatewayOrderNo string
	Page           int
	PageSize       int
}

func (r Repository) List(ctx context.Context, input ListInput) ([]*ent.PaymentReconciliation, int, error) {
	query := r.client.PaymentReconciliation.Query()
	if input.Status != "" {
		query.Where(paymentreconciliation.Status(input.Status))
	}
	if input.Channel != "" {
		query.Where(paymentreconciliation.Channel(input.Channel))
	}
	if input.GatewayOrderNo != "" {
		query.Where(paymentreconciliation.GatewayOrderNoContains(input.GatewayOrderNo))
	}
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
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
	items, err := query.Order(ent.Desc(paymentreconciliation.FieldUpdatedAt)).Offset((page - 1) * pageSize).Limit(pageSize).All(ctx)
	return items, total, err
}

func (r Repository) CompleteAttempt(ctx context.Context, id int, input CompleteAttemptInput) (*ent.PaymentReconciliation, error) {
	if strings.TrimSpace(input.ClaimToken) == "" {
		return nil, ErrClaimConflict
	}
	update := r.client.PaymentReconciliation.Update().
		Where(paymentreconciliation.ID(id), paymentreconciliation.Status("processing"), paymentreconciliation.ClaimToken(input.ClaimToken)).
		SetStatus(input.Status).
		SetAttemptCount(input.AttemptCount).
		SetProviderSnapshot(input.ProviderSnapshot).
		ClearClaimToken()
	if input.NextAttemptAt != nil {
		update.SetNextAttemptAt(*input.NextAttemptAt)
	} else {
		update.ClearNextAttemptAt()
	}
	if input.LastProviderStatus != "" {
		update.SetLastProviderStatus(input.LastProviderStatus)
	} else {
		update.ClearLastProviderStatus()
	}
	if input.LastError != "" {
		update.SetLastError(input.LastError)
	} else {
		update.ClearLastError()
	}
	if input.ResolvedAt != nil {
		update.SetResolvedAt(*input.ResolvedAt)
	} else {
		update.ClearResolvedAt()
	}
	affected, err := update.Save(ctx)
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		return nil, ErrClaimConflict
	}
	return r.FindByID(ctx, id)
}

func (r Repository) ListDue(ctx context.Context, now time.Time, limit int) ([]*ent.PaymentReconciliation, error) {
	if limit < 1 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	return r.client.PaymentReconciliation.Query().
		Where(paymentreconciliation.Status("pending"), paymentreconciliation.NextAttemptAtNotNil(), paymentreconciliation.NextAttemptAtLTE(now)).
		Order(ent.Asc(paymentreconciliation.FieldNextAttemptAt)).
		Limit(limit).
		All(ctx)
}

func (r Repository) RecoverStale(ctx context.Context, cutoff time.Time) (int, error) {
	return r.client.PaymentReconciliation.Update().
		Where(paymentreconciliation.Status("processing"), paymentreconciliation.LastAttemptAtNotNil(), paymentreconciliation.LastAttemptAtLTE(cutoff)).
		SetStatus("pending").
		SetNextAttemptAt(cutoff.Add(5 * time.Minute)).
		ClearClaimToken().
		Save(ctx)
}

func (r Repository) ResetForRetry(ctx context.Context, id int, now time.Time) (*ent.PaymentReconciliation, error) {
	if _, err := r.client.PaymentReconciliation.UpdateOneID(id).
		SetStatus("pending").
		SetAttemptCount(0).
		SetNextAttemptAt(now).
		ClearLastAttemptAt().
		ClearClaimToken().
		ClearLastError().
		ClearResolvedAt().
		Save(ctx); err != nil {
		return nil, err
	}
	return r.FindByID(ctx, id)
}

func (r Repository) RequestActiveQuery(ctx context.Context, id int, now time.Time) (*ent.PaymentReconciliation, bool, error) {
	affected, err := r.client.PaymentReconciliation.Update().
		Where(
			paymentreconciliation.ID(id),
			paymentreconciliation.Status("pending"),
			paymentreconciliation.ActiveQueryRequestedAtIsNil(),
		).
		SetActiveQueryRequestedAt(now).
		SetNextAttemptAt(now).
		Save(ctx)
	if err != nil || affected == 0 {
		if err != nil {
			return nil, false, err
		}
		item, findErr := r.FindByID(ctx, id)
		return item, false, findErr
	}
	item, err := r.FindByID(ctx, id)
	return item, true, err
}

func (r Repository) ReleaseActiveQueryRequest(ctx context.Context, id int, requestedAt time.Time) error {
	_, err := r.client.PaymentReconciliation.Update().
		Where(
			paymentreconciliation.ID(id),
			paymentreconciliation.Status("pending"),
			paymentreconciliation.ActiveQueryRequestedAtEQ(requestedAt),
		).
		ClearActiveQueryRequestedAt().
		Save(ctx)
	return err
}

func (r Repository) ListEligibleOrders(ctx context.Context, limit int) ([]*ent.PaymentOrder, error) {
	if limit < 1 {
		limit = 100
	}
	return r.client.PaymentOrder.Query().
		Where(
			paymentorder.Status("pending"),
			paymentorder.ChannelAccountIDNotNil(),
			paymentorder.ProviderOrderNoNotNil(),
		).
		Limit(limit).
		All(ctx)
}
