package service

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"payment-gateway/internal/platform/httpx"
)

const closeCheckStreamName = "payment:close-checks"

func CloseCheckStreamName() string { return closeCheckStreamName }

type CloseCheckEnqueuer interface {
	EnqueuePaymentCloseCheck(context.Context, int) error
}

type redisCloseCheckEnqueuer struct{ client *redis.Client }

type redisCloseQueryLimiter struct {
	store httpx.RateLimitStore
}

func NewRedisCloseQueryLimiter(client *redis.Client) CloseQueryLimiter {
	return redisCloseQueryLimiter{store: httpx.NewRedisRateLimitStore(client)}
}

func (l redisCloseQueryLimiter) AllowCloseQuery(ctx context.Context, accountID int) (bool, error) {
	count, err := l.store.Incr(ctx, "payment:close-checks:limit:"+strconv.Itoa(accountID), time.Minute)
	return count <= 10, err
}

func NewRedisCloseCheckEnqueuer(client *redis.Client) CloseCheckEnqueuer {
	if client == nil {
		return nil
	}
	return redisCloseCheckEnqueuer{client: client}
}

func (e redisCloseCheckEnqueuer) EnqueuePaymentCloseCheck(ctx context.Context, id int) error {
	if e.client == nil {
		return errors.New("redis client is required")
	}
	return e.client.XAdd(ctx, &redis.XAddArgs{Stream: closeCheckStreamName, Values: map[string]any{"close_check_id": strconv.Itoa(id)}}).Err()
}
