//go:build integration

package tests

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/repository/postgres"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/usecase"
)

type fakeBroker struct {
	mu   sync.Mutex
	down bool
	ids  []int64
}

func (f *fakeBroker) Publish(_ context.Context, events []domain.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return errors.New("broker down")
	}
	for _, e := range events {
		f.ids = append(f.ids, e.ID)
	}
	return nil
}

func makeTransfers(t *testing.T, pool *pgxpool.Pool, svc *usecase.LedgerService, n int) {
	t.Helper()
	a, b := newAccount(t, pool, "1000"), newAccount(t, pool, "1")
	for range n {
		if _, err := svc.Transfer(context.Background(), input(a, b, "1", uuid.NewString())); err != nil {
			t.Fatal(err)
		}
	}
}

func unpublished(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox_events WHERE published_at IS NULL`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestOutboxKeepsEventsWhileBrokerIsDown(t *testing.T) {
	pool, svc := setup(t)
	makeTransfers(t, pool, svc, 5)
	broker := &fakeBroker{down: true}
	relay := usecase.NewOutboxRelay(postgres.NewOutbox(pool), broker)

	if _, err := relay.Flush(context.Background()); err == nil {
		t.Fatal("expected publish error")
	}
	if n := unpublished(t, pool); n != 5 {
		t.Fatalf("unpublished = %d, want 5", n)
	}

	broker.down = false
	n, err := relay.Flush(context.Background())
	if err != nil || n != 5 {
		t.Fatalf("flush = %d, %v", n, err)
	}
	if unpublished(t, pool) != 0 || !slices.IsSorted(broker.ids) {
		t.Errorf("ids = %v", broker.ids)
	}
}

func TestConcurrentRelaysDoNotDuplicate(t *testing.T) {
	pool, svc := setup(t)
	makeTransfers(t, pool, svc, 30)
	broker := &fakeBroker{}
	relay := usecase.NewOutboxRelay(postgres.NewOutbox(pool), broker)

	concurrently(10, func(int) {
		if _, err := relay.Flush(context.Background()); err != nil {
			t.Error(err)
		}
	})

	slices.Sort(broker.ids)
	if len(broker.ids) != 30 || len(slices.Compact(broker.ids)) != 30 {
		t.Errorf("published ids = %v", broker.ids)
	}
}
