package repository

import (
	"context"
	"errors"
	"time"

	"payment-gateway/ent"
	"payment-gateway/ent/webhookdelivery"
	"payment-gateway/ent/webhookdeliveryreplay"
)

var ErrReplayInProgress = errors.New("another replay operation is still pending")

// A replay's HTTP request and result write have a combined timeout of 15 seconds.
const replayProcessingWindow = time.Minute

type ReplayDeliveryInput struct {
	OperatorID  int
	OperationID string
	Reason      string
	Now         time.Time
}

func (r Repository) StartReplay(ctx context.Context, delivery *ent.WebhookDelivery, input ReplayDeliveryInput) (*ent.WebhookDeliveryReplay, bool, error) {
	tx, err := r.client.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	rollback := func(cause error) (*ent.WebhookDeliveryReplay, bool, error) {
		_ = tx.Rollback()
		return nil, false, cause
	}
	// Serialize the replay check-and-create on the stable parent row. Updating
	// updated_at to its existing value obtains a row lock without changing the
	// original delivery's observable state.
	if _, err := tx.WebhookDelivery.Update().
		Where(webhookdelivery.ID(delivery.ID)).
		SetUpdatedAt(delivery.UpdatedAt).
		Save(ctx); err != nil {
		return rollback(err)
	}
	if _, err := tx.WebhookDeliveryReplay.Update().Where(
		webhookdeliveryreplay.WebhookDeliveryID(delivery.ID),
		webhookdeliveryreplay.Status("processing"),
		webhookdeliveryreplay.CreatedAtLTE(input.Now.Add(-replayProcessingWindow)),
	).SetStatus("unknown").
		SetLastError("Replay result was not recorded before the processing window elapsed").
		SetCompletedAt(input.Now).Save(ctx); err != nil {
		return rollback(err)
	}
	existing, err := tx.WebhookDeliveryReplay.Query().Where(
		webhookdeliveryreplay.WebhookDeliveryID(delivery.ID),
		webhookdeliveryreplay.OperationID(input.OperationID),
	).Only(ctx)
	if err == nil {
		if err := tx.Commit(); err != nil {
			return nil, false, err
		}
		existing.Unwrap()
		return existing, false, nil
	}
	if !ent.IsNotFound(err) {
		return rollback(err)
	}
	_, err = tx.WebhookDeliveryReplay.Query().Where(
		webhookdeliveryreplay.WebhookDeliveryID(delivery.ID),
		webhookdeliveryreplay.Status("processing"),
	).Only(ctx)
	if err == nil {
		return rollback(ErrReplayInProgress)
	}
	if !ent.IsNotFound(err) {
		return rollback(err)
	}
	item, err := tx.WebhookDeliveryReplay.Create().
		SetWebhookDeliveryID(delivery.ID).
		SetOperatorID(input.OperatorID).
		SetOperationID(input.OperationID).
		SetReason(input.Reason).
		SetPreviousResult(deliveryResultSnapshot(delivery)).
		SetCreatedAt(input.Now).
		Save(ctx)
	if err != nil {
		return rollback(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return item, true, nil
}

func (r Repository) CompleteReplay(ctx context.Context, replayID int, result DeliveryAttemptInput) (*ent.WebhookDeliveryReplay, error) {
	return r.client.WebhookDeliveryReplay.UpdateOneID(replayID).
		Where(webhookdeliveryreplay.Status("processing")).
		SetStatus(result.Status).
		SetLastStatusCode(result.LastStatusCode).
		SetLastResponseBody(result.LastResponseBody).
		SetLastError(result.LastError).
		SetCompletedAt(result.LastAttemptAt).
		Save(ctx)
}

func (r Repository) ListDeliveryReplays(ctx context.Context, id int) ([]*ent.WebhookDeliveryReplay, error) {
	return r.client.WebhookDeliveryReplay.Query().
		Where(webhookdeliveryreplay.WebhookDeliveryID(id)).
		Order(ent.Asc(webhookdeliveryreplay.FieldCreatedAt), ent.Asc(webhookdeliveryreplay.FieldID)).
		All(ctx)
}

func deliveryResultSnapshot(delivery *ent.WebhookDelivery) map[string]any {
	return map[string]any{
		"status":             delivery.Status,
		"attempt_count":      delivery.AttemptCount,
		"last_attempt_at":    delivery.LastAttemptAt,
		"last_status_code":   delivery.LastStatusCode,
		"last_response_body": delivery.LastResponseBody,
		"last_error":         delivery.LastError,
		"succeeded_at":       delivery.SucceededAt,
	}
}
