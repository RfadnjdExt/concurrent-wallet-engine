package usecase

import (
	"context"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
)

type LedgerTx interface {
	LockWallets(ctx context.Context, ids ...uuid.UUID) (map[uuid.UUID]domain.Wallet, error)
	FindByIdempotencyKey(ctx context.Context, userID uuid.UUID, key string) (*domain.Transaction, error)
	InsertTransaction(ctx context.Context, t *domain.Transaction) error
	InsertEntries(ctx context.Context, entries ...domain.LedgerEntry) error
	UpdateBalance(ctx context.Context, walletID uuid.UUID, balance decimal.Decimal) error
	InsertOutbox(ctx context.Context, transactionID uuid.UUID, eventType string, payload []byte) error
}

type TxManager interface {
	WithinTx(ctx context.Context, fn func(LedgerTx) error) error
}
