package webhookstest

import (
	"errors"
	"testing"
	"time"

	"entgo.io/ent/dialect"

	"payment-gateway/ent/enttest"
	webhookrepo "payment-gateway/internal/domain/webhooks/repository"
	webhooksvc "payment-gateway/internal/domain/webhooks/service"
)

func TestHistoricalWebhookRepairRequiresConfirmedTargetAndIsIdempotent(t *testing.T) {
	client := enttest.Open(t, dialect.SQLite, "file:webhook_history?mode=memory&cache=shared&_fk=1")
	defer client.Close()
	ctx := t.Context()
	const target = "https://merchant.example.com/notify"
	createApp(t, client, "history", target)
	first := createPaidOrder(t, client, "history", "history_1")
	second := createPaidOrder(t, client, "history", "history_2")
	service := webhooksvc.New(client)
	input := webhooksvc.HistoryInput{
		EventType: webhooksvc.EventPaymentSucceeded,
		From:      time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), Limit: 1,
	}
	page, err := service.AuditHistory(ctx, input)
	if err != nil || len(page.Items) != 1 || page.Items[0].Status != "missing_event" || page.NextAfterID != first.ID {
		t.Fatalf("first audit page = %#v, err=%v", page, err)
	}
	input.AfterID = page.NextAfterID
	page, err = service.AuditHistory(ctx, input)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != second.ID {
		t.Fatalf("second audit page = %#v, err=%v", page, err)
	}
	if _, err := service.RepairHistory(ctx, input.EventType, first.ID, "https://wrong.example.com/notify"); !errors.Is(err, webhooksvc.ErrHistoryTargetChanged) {
		t.Fatalf("repair with wrong target: %v", err)
	}
	_, total, err := webhookrepo.New(client).ListEvents(ctx, webhookrepo.ListEventsInput{})
	if err != nil || total != 0 {
		t.Fatalf("audit or rejected repair persisted an event: count=%d err=%v", total, err)
	}
	delivery, err := service.RepairHistory(ctx, input.EventType, first.ID, target)
	if err != nil || delivery == nil || delivery.TargetURL != target {
		t.Fatalf("repair = %#v, err=%v", delivery, err)
	}
	repeated, err := service.RepairHistory(ctx, input.EventType, first.ID, target)
	if err != nil || repeated == nil || repeated.ID != delivery.ID {
		t.Fatalf("repeated repair = %#v, err=%v", repeated, err)
	}
}
