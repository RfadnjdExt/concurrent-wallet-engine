//go:build integration

package tests

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/repository/postgres"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/usecase"
)

const (
	systemWallet = "00000000-0000-0000-0000-000000000001"
	requests     = 100
)

type account struct {
	user, wallet uuid.UUID
}

func setup(t *testing.T) (*pgxpool.Pool, *usecase.LedgerService) {
	t.Helper()
	ctx := context.Background()

	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		raw = "postgres://ledger:ledger_dev_only@localhost:5432/ledger?sslmode=disable"
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	schema := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")

	admin, err := postgres.NewPool(ctx, raw, 1)
	if err != nil {
		t.Fatalf("postgres unavailable: %v", err)
	}
	t.Cleanup(admin.Close)
	must(t, admin, "CREATE SCHEMA "+schema)
	t.Cleanup(func() { must(t, admin, "DROP SCHEMA "+schema+" CASCADE") })

	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	pool, err := postgres.NewPool(ctx, u.String(), 25)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	migration, err := os.ReadFile("../migrations/001_init_ledger.sql")
	if err != nil {
		t.Fatal(err)
	}
	must(t, pool, string(migration))

	return pool, usecase.NewLedgerService(retryBusy{postgres.NewTxManager(pool)})
}

func must(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func newAccount(t *testing.T, pool *pgxpool.Pool, funds string) account {
	t.Helper()
	ctx := context.Background()
	a := account{user: uuid.New(), wallet: uuid.New()}
	must(t, pool, `INSERT INTO users (id, email, full_name) VALUES ($1, $2, 'Test')`, a.user, a.user.String()+"@test.local")
	must(t, pool, `INSERT INTO wallets (id, user_id, account_type, normal_balance) VALUES ($1, $2, 'USER', 'CREDIT')`, a.wallet, a.user)

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)

	id := uuid.New()
	exec := func(sql string, args ...any) {
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO transactions (id, initiator_user_id, idempotency_key, request_hash, type, amount, currency)
        VALUES ($1, $2, $3, repeat('0', 64), 'TOPUP', $4, 'IDR')`, id, a.user, id.String(), funds)
	exec(`UPDATE wallets SET balance = balance + $2 WHERE id IN ($1, $3)`, a.wallet, funds, systemWallet)
	exec(`INSERT INTO ledger_entries (transaction_id, wallet_id, currency, direction, amount, balance_after)
        SELECT $1, id, currency, CASE WHEN id = $2 THEN 'CREDIT' ELSE 'DEBIT' END, $4, balance
          FROM wallets WHERE id IN ($2, $3)`, id, a.wallet, systemWallet, funds)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return a
}

func input(from, to account, amount, key string) usecase.TransferInput {
	return usecase.TransferInput{
		UserID:              from.user,
		SourceWalletID:      from.wallet,
		DestinationWalletID: to.wallet,
		Amount:              amount,
		IdempotencyKey:      key,
	}
}

func concurrently(n int, fn func(i int)) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			fn(i)
		}()
	}
	close(start)
	wg.Wait()
}

func assertBalance(t *testing.T, pool *pgxpool.Pool, a account, want string) {
	t.Helper()
	var got decimal.Decimal
	if err := pool.QueryRow(context.Background(), `SELECT balance FROM wallets WHERE id = $1`, a.wallet).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if !got.Equal(decimal.RequireFromString(want)) {
		t.Errorf("balance = %s, want %s", got, want)
	}
}

func assertConsistent(t *testing.T, pool *pgxpool.Pool, transfers int) {
	t.Helper()
	var mismatches, count, events int
	err := pool.QueryRow(context.Background(), `
        SELECT (SELECT count(*) FROM wallet_reconciliation WHERE difference <> 0),
               (SELECT count(*) FROM transactions WHERE type = 'TRANSFER'),
               (SELECT count(*) FROM outbox_events)`).Scan(&mismatches, &count, &events)
	if err != nil {
		t.Fatal(err)
	}
	if mismatches != 0 || count != transfers || events != transfers {
		t.Errorf("mismatches=%d transfers=%d events=%d, want 0, %d, %d", mismatches, count, events, transfers, transfers)
	}
}

func TestConcurrentTransfersNeverOverdraw(t *testing.T) {
	pool, svc := setup(t)
	a, b := newAccount(t, pool, "500"), newAccount(t, pool, "1")

	var mu sync.Mutex
	succeeded, rejected := 0, 0
	concurrently(requests, func(int) {
		_, err := svc.Transfer(context.Background(), input(a, b, "10", uuid.NewString()))
		mu.Lock()
		defer mu.Unlock()
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, domain.ErrInsufficientFunds):
			rejected++
		default:
			t.Error(err)
		}
	})

	if succeeded != 50 || rejected != 50 {
		t.Errorf("succeeded=%d rejected=%d, want 50 and 50", succeeded, rejected)
	}
	assertBalance(t, pool, a, "0")
	assertBalance(t, pool, b, "501")
	assertConsistent(t, pool, 50)
}

func TestOppositeTransfersDoNotDeadlock(t *testing.T) {
	pool, svc := setup(t)
	a, b := newAccount(t, pool, "1000"), newAccount(t, pool, "1000")

	concurrently(requests*2, func(i int) {
		from, to := a, b
		if i%2 == 1 {
			from, to = b, a
		}
		if _, err := svc.Transfer(context.Background(), input(from, to, "1.2500", uuid.NewString())); err != nil {
			t.Error(err)
		}
	})

	assertBalance(t, pool, a, "1000")
	assertBalance(t, pool, b, "1000")
	assertConsistent(t, pool, requests*2)
}

func TestDuplicateRequestsDebitOnce(t *testing.T) {
	pool, svc := setup(t)
	a, b := newAccount(t, pool, "100"), newAccount(t, pool, "1")
	key := uuid.NewString()

	var mu sync.Mutex
	fresh := 0
	ids := map[uuid.UUID]bool{}
	concurrently(requests, func(int) {
		res, err := svc.Transfer(context.Background(), input(a, b, "100", key))
		if err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		ids[res.Transaction.ID] = true
		if !res.Replayed {
			fresh++
		}
	})

	if fresh != 1 || len(ids) != 1 {
		t.Errorf("fresh=%d distinct=%d, want 1 and 1", fresh, len(ids))
	}
	_, err := svc.Transfer(context.Background(), input(a, b, "99", key))
	if !errors.Is(err, domain.ErrIdempotencyConflict) {
		t.Errorf("err = %v, want idempotency conflict", err)
	}
	assertBalance(t, pool, a, "0")
	assertConsistent(t, pool, 1)
}

func TestRejectsForeignSourceWallet(t *testing.T) {
	pool, svc := setup(t)
	a, b := newAccount(t, pool, "100"), newAccount(t, pool, "1")

	in := input(a, b, "10", uuid.NewString())
	in.UserID = b.user
	if _, err := svc.Transfer(context.Background(), in); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("err = %v, want forbidden", err)
	}
	assertBalance(t, pool, a, "100")
	assertConsistent(t, pool, 0)
}
