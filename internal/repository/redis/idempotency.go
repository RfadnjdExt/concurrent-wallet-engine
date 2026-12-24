package redis

import (
	"context"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

type IdempotencyStore struct {
	client *goredis.Client
}

func NewIdempotencyStore(client *goredis.Client) *IdempotencyStore {
	return &IdempotencyStore{client: client}
}

func (s *IdempotencyStore) Reserve(ctx context.Context, key string, value []byte, ttl time.Duration) ([]byte, bool, error) {
	ok, err := s.client.SetNX(ctx, key, value, ttl).Result()
	if err != nil || ok {
		return nil, ok, err
	}
	existing, err := s.client.Get(ctx, key).Bytes()
	return existing, false, err
}

func (s *IdempotencyStore) Save(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return s.client.Set(ctx, key, value, ttl).Err()
}

func (s *IdempotencyStore) Delete(ctx context.Context, key string) error {
	return s.client.Del(ctx, key).Err()
}
