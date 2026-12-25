//go:build integration

package tests

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/usecase"
)

var systemCash = account{wallet: domain.SystemCashWalletID}

func newMerchant(t *testing.T, pool *pgxpool.Pool) account {
	t.Helper()
	m := account{user: uuid.New(), wallet: uuid.New()}
	must(t, pool, `INSERT INTO users (id, email, full_name) VALUES ($1, $2, 'Merchant')`, m.user, m.user.String()+"@test.local")
	must(t, pool, `INSERT INTO wallets (id, user_id, account_type, normal_balance) VALUES ($1, $2, 'MERCHANT', 'CREDIT')`, m.wallet, m.user)
	return m
}

func topUp(a account, amount, key string) usecase.TopUpInput {
	return usecase.TopUpInput{UserID: a.user, WalletID: a.wallet, Amount: amount, IdempotencyKey: key}
}

func payment(from, to account, amount, key string) usecase.PaymentInput {
	return usecase.PaymentInput{UserID: from.user, SourceWalletID: from.wallet, MerchantWalletID: to.wallet, Amount: amount, IdempotencyKey: key}
}

func assertReconciled(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var mismatches int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM wallet_reconciliation WHERE difference <> 0`).Scan(&mismatches); err != nil {
		t.Fatal(err)
	}
	if mismatches != 0 {
		t.Errorf("mismatches = %d", mismatches)
	}
}

func TestConcurrentTopUps(t *testing.T) {
	pool, svc := setup(t)
	wallets := []account{newAccount(t, pool, "1"), newAccount(t, pool, "1"), newAccount(t, pool, "1"), newAccount(t, pool, "1")}

	concurrently(requests, func(i int) {
		if _, err := svc.TopUp(context.Background(), topUp(wallets[i%4], "10", uuid.NewString())); err != nil {
			t.Error(err)
		}
	})

	for _, w := range wallets {
		assertBalance(t, pool, w, "251")
	}
	assertBalance(t, pool, systemCash, "1004")
	assertReconciled(t, pool)
}

func TestConcurrentPaymentsNeverOverdraw(t *testing.T) {
	pool, svc := setup(t)
	a, m := newAccount(t, pool, "500"), newMerchant(t, pool)

	var mu sync.Mutex
	succeeded := 0
	concurrently(requests, func(int) {
		_, err := svc.Payment(context.Background(), payment(a, m, "10", uuid.NewString()))
		mu.Lock()
		defer mu.Unlock()
		switch {
		case err == nil:
			succeeded++
		case !errors.Is(err, domain.ErrInsufficientFunds):
			t.Error(err)
		}
	})

	if succeeded != 50 {
		t.Errorf("succeeded = %d, want 50", succeeded)
	}
	assertBalance(t, pool, a, "0")
	assertBalance(t, pool, m, "500")
	assertReconciled(t, pool)
}

func TestMixedOperationsDoNotDeadlock(t *testing.T) {
	pool, svc := setup(t)
	a, b, m := newAccount(t, pool, "1000"), newAccount(t, pool, "1000"), newMerchant(t, pool)

	concurrently(requests*2, func(i int) {
		ctx, key := context.Background(), uuid.NewString()
		var err error
		switch i % 4 {
		case 0:
			_, err = svc.TopUp(ctx, topUp(a, "2", key))
		case 1:
			_, err = svc.Transfer(ctx, input(a, b, "1", key))
		case 2:
			_, err = svc.Transfer(ctx, input(b, a, "1", key))
		case 3:
			_, err = svc.Payment(ctx, payment(a, m, "2", key))
		}
		if err != nil {
			t.Error(err)
		}
	})

	assertBalance(t, pool, a, "1000")
	assertBalance(t, pool, b, "1000")
	assertBalance(t, pool, m, "100")
	assertBalance(t, pool, systemCash, "2100")
	assertReconciled(t, pool)
}

func TestAccountRules(t *testing.T) {
	pool, svc := setup(t)
	ctx := context.Background()
	a, b, m := newAccount(t, pool, "100"), newAccount(t, pool, "100"), newMerchant(t, pool)

	_, err := svc.Payment(ctx, payment(a, b, "10", uuid.NewString()))
	if !errors.Is(err, domain.ErrInvalidRequest) {
		t.Errorf("payment to user: %v", err)
	}
	_, err = svc.Transfer(ctx, input(a, m, "10", uuid.NewString()))
	if !errors.Is(err, domain.ErrInvalidRequest) {
		t.Errorf("transfer to merchant: %v", err)
	}
	foreign := topUp(a, "10", uuid.NewString())
	foreign.UserID = b.user
	if _, err = svc.TopUp(ctx, foreign); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("foreign top-up: %v", err)
	}

	key := uuid.NewString()
	first, err := svc.TopUp(ctx, topUp(a, "10", key))
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.TopUp(ctx, topUp(a, "10", key))
	if err != nil || !second.Replayed || second.Transaction.ID != first.Transaction.ID {
		t.Errorf("replay: %+v %v", second, err)
	}

	assertBalance(t, pool, a, "110")
	assertBalance(t, pool, b, "100")
	assertReconciled(t, pool)
}
