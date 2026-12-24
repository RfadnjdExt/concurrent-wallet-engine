package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/usecase"
)

type TxManager struct {
	pool *pgxpool.Pool
}

func NewTxManager(pool *pgxpool.Pool) *TxManager {
	return &TxManager{pool: pool}
}

func (m *TxManager) WithinTx(ctx context.Context, fn func(usecase.LedgerTx) error) error {
	err := pgx.BeginTxFunc(ctx, m.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		return fn(ledgerTx{tx})
	})
	return mapError(err)
}

func mapError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch {
	case pgErr.Code == "40P01" || pgErr.Code == "55P03":
		return fmt.Errorf("%w: %w", domain.ErrBusy, err)
	case pgErr.Code == "23505" && pgErr.ConstraintName == "transactions_initiator_user_id_idempotency_key_key":
		return fmt.Errorf("%w: %w", domain.ErrIdempotencyConflict, err)
	}
	return err
}

type ledgerTx struct {
	tx pgx.Tx
}

func (l ledgerTx) LockWallets(ctx context.Context, ids ...uuid.UUID) (map[uuid.UUID]domain.Wallet, error) {
	rows, err := l.tx.Query(ctx, `
        SELECT id, user_id, account_type, normal_balance, currency, balance, updated_at
          FROM wallets
         WHERE id = ANY($1)
         ORDER BY id ASC
           FOR UPDATE`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	wallets := make(map[uuid.UUID]domain.Wallet, len(ids))
	for rows.Next() {
		var w domain.Wallet
		if err := rows.Scan(&w.ID, &w.UserID, &w.AccountType, &w.NormalBalance, &w.Currency, &w.Balance, &w.UpdatedAt); err != nil {
			return nil, err
		}
		wallets[w.ID] = w
	}
	return wallets, rows.Err()
}

func (l ledgerTx) FindByIdempotencyKey(ctx context.Context, userID uuid.UUID, key string) (*domain.Transaction, error) {
	var t domain.Transaction
	err := l.tx.QueryRow(ctx, `
        SELECT id, initiator_user_id, idempotency_key, request_hash, type, amount, currency, created_at
          FROM transactions
         WHERE initiator_user_id = $1 AND idempotency_key = $2`, userID, key).
		Scan(&t.ID, &t.InitiatorUserID, &t.IdempotencyKey, &t.RequestHash, &t.Type, &t.Amount, &t.Currency, &t.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (l ledgerTx) InsertTransaction(ctx context.Context, t *domain.Transaction) error {
	return l.tx.QueryRow(ctx, `
        INSERT INTO transactions (id, initiator_user_id, idempotency_key, request_hash, type, amount, currency)
        VALUES ($1, $2, $3, $4, $5, $6, $7)
        RETURNING created_at`,
		t.ID, t.InitiatorUserID, t.IdempotencyKey, t.RequestHash, t.Type, t.Amount, t.Currency).
		Scan(&t.CreatedAt)
}

func (l ledgerTx) InsertEntries(ctx context.Context, entries ...domain.LedgerEntry) error {
	for _, e := range entries {
		_, err := l.tx.Exec(ctx, `
            INSERT INTO ledger_entries (transaction_id, wallet_id, currency, direction, amount, balance_after)
            SELECT $1, id, currency, $3, $4, $5 FROM wallets WHERE id = $2`,
			e.TransactionID, e.WalletID, e.Direction, e.Amount, e.BalanceAfter)
		if err != nil {
			return err
		}
	}
	return nil
}

func (l ledgerTx) UpdateBalance(ctx context.Context, walletID uuid.UUID, balance decimal.Decimal) error {
	_, err := l.tx.Exec(ctx, `UPDATE wallets SET balance = $2, updated_at = now() WHERE id = $1`, walletID, balance)
	return err
}

func (l ledgerTx) InsertOutbox(ctx context.Context, transactionID uuid.UUID, eventType string, payload []byte) error {
	_, err := l.tx.Exec(ctx, `INSERT INTO outbox_events (transaction_id, event_type, payload) VALUES ($1, $2, $3)`,
		transactionID, eventType, string(payload))
	return err
}
