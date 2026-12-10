package webhookstest

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	_ "github.com/lib/pq"

	"payment-gateway/ent"
	"payment-gateway/ent/enttest"
	webhookrepo "payment-gateway/internal/domain/webhooks/repository"
)

func TestPostgresWebhookReplayHasOneConcurrentOwner(t *testing.T) {
	dsn := os.Getenv("STARPAY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set STARPAY_TEST_POSTGRES_DSN to an isolated PostgreSQL test database")
	}
	ctx := t.Context()
	client := enttest.Open(t, dialect.Postgres, dsn)
	defer client.Close()
	repo := webhookrepo.New(client)
	first, second := concurrentReplayStart(t, ctx, client, repo, "replay-a", "replay-b")
	if (first.err != nil && !errors.Is(first.err, webhookrepo.ErrReplayInProgress)) || (second.err != nil && !errors.Is(second.err, webhookrepo.ErrReplayInProgress)) {
		t.Fatalf("concurrent replay errors = %v, %v", first.err, second.err)
	}
	if first.created == second.created {
		t.Fatalf("created results = %#v, %#v, want exactly one owner", first, second)
	}
	first, second = concurrentReplayStart(t, ctx, client, repo, "same-operation", "same-operation")
	if first.err != nil || second.err != nil || first.created == second.created || first.replayID == 0 || first.replayID != second.replayID {
		t.Fatalf("same operation results = %#v, %#v, want idempotent replay", first, second)
	}
}

type replayStartResult struct {
	created  bool
	replayID int
	err      error
}

func concurrentReplayStart(t *testing.T, ctx context.Context, client *ent.Client, repo webhookrepo.Repository, firstOperationID, secondOperationID string) (replayStartResult, replayStartResult) {
	t.Helper()
	deliveryID := seedPendingDelivery(t, client, "https://merchant.example.com/replay", time.Now().Add(-time.Minute))
	now := time.Now()
	if _, err := client.WebhookDelivery.UpdateOneID(deliveryID).SetStatus("succeeded").SetSucceededAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	delivery, err := client.WebhookDelivery.Get(ctx, deliveryID)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan replayStartResult, 2)
	for _, operationID := range []string{firstOperationID, secondOperationID} {
		operationID := operationID
		go func() {
			<-start
			replay, created, err := repo.StartReplay(ctx, delivery, webhookrepo.ReplayDeliveryInput{OperatorID: 1, OperationID: operationID, Reason: operationID, Now: time.Now()})
			result := replayStartResult{created: created, err: err}
			if replay != nil {
				result.replayID = replay.ID
			}
			results <- result
		}()
	}
	close(start)
	return <-results, <-results
}

func TestPostgresWebhookClaimHasOneWinner(t *testing.T) {
	dsn := os.Getenv("STARPAY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set STARPAY_TEST_POSTGRES_DSN to an isolated PostgreSQL test database")
	}
	ctx := t.Context()
	client := enttest.Open(t, dialect.Postgres, dsn)
	defer client.Close()
	now := time.Now()
	deliveryID := seedPendingDelivery(t, client, "https://merchant.example.com/notify", now.Add(-time.Minute))
	repo := webhookrepo.New(client)
	start := make(chan struct{})
	results := make(chan error, 8)
	var group sync.WaitGroup
	for range cap(results) {
		group.Go(func() {
			<-start
			_, _, err := repo.ClaimDelivery(ctx, deliveryID, now, time.Minute)
			results <- err
		})
	}
	close(start)
	group.Wait()
	close(results)
	winners := 0
	for err := range results {
		if err == nil {
			winners++
		} else if !errors.Is(err, webhookrepo.ErrDeliveryClaimed) {
			t.Fatalf("ClaimDelivery() error = %v", err)
		}
	}
	if winners != 1 {
		t.Fatalf("claim winners = %d, want 1", winners)
	}
}
