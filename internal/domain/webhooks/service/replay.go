package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"payment-gateway/ent"
	webhookrepo "payment-gateway/internal/domain/webhooks/repository"
)

var (
	ErrDeliveryNotReplayable = errors.New("only succeeded webhook deliveries can be replayed")
	ErrReplayInProgress      = errors.New("another replay operation is awaiting a result")
	ErrReplayOperationID     = errors.New("webhook replay operation ID is required and must be 128 characters or less")
	ErrReplayConflict        = errors.New("webhook replay operation ID was used with different inputs")
)

type ReplayDeliveryInput struct {
	OperatorID  int
	OperationID string
	Reason      string
}

func (s Service) ReplayDelivery(ctx context.Context, id int, input ReplayDeliveryInput) (*ent.WebhookDeliveryReplay, error) {
	input.OperationID = strings.TrimSpace(input.OperationID)
	input.Reason = strings.TrimSpace(input.Reason)
	if err := validateDeliveryOperation(input.OperatorID, input.Reason); err != nil {
		return nil, err
	}
	if input.OperationID == "" || len(input.OperationID) > 128 {
		return nil, ErrReplayOperationID
	}
	delivery, err := s.webhooks.FindDeliveryByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if delivery.Status != "succeeded" || delivery.SucceededAt == nil {
		return nil, ErrDeliveryNotReplayable
	}
	event, err := s.webhooks.FindEventByID(ctx, delivery.EventID)
	if err != nil {
		return nil, err
	}
	replay, created, err := s.webhooks.StartReplay(ctx, delivery, webhookrepo.ReplayDeliveryInput{
		OperatorID:  input.OperatorID,
		OperationID: input.OperationID,
		Reason:      input.Reason,
		Now:         s.now(),
	})
	if err != nil {
		if errors.Is(err, webhookrepo.ErrReplayInProgress) {
			return nil, ErrReplayInProgress
		}
		return nil, err
	}
	if !created {
		if replay.OperatorID != input.OperatorID || replay.Reason != input.Reason {
			return nil, ErrReplayConflict
		}
		return replay, nil
	}
	requestCtx, cancelRequest := context.WithTimeout(ctx, deliveryHTTPTimeout)
	code, body, sendErr := s.postDelivery(requestCtx, delivery, event)
	cancelRequest()
	result := webhookrepo.DeliveryAttemptInput{
		Status:           "succeeded",
		LastStatusCode:   code,
		LastResponseBody: body,
		LastAttemptAt:    s.now(),
	}
	switch {
	case sendErr != nil:
		result.Status, result.LastError = "failed", sendErr.Error()
	case code < http.StatusOK || code >= http.StatusMultipleChoices:
		result.Status, result.LastError = "failed", "non-success HTTP response"
	}
	// Preserve the attempt outcome if the admin request disconnects after sending.
	saveCtx, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelSave()
	return s.webhooks.CompleteReplay(saveCtx, replay.ID, result)
}

func (s Service) ListDeliveryReplays(ctx context.Context, id int) ([]*ent.WebhookDeliveryReplay, error) {
	return s.webhooks.ListDeliveryReplays(ctx, id)
}
