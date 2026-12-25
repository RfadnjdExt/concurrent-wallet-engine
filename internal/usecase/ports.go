package usecase

import (
	"context"

	"github.com/google/uuid"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
)

type Journal struct {
	Transaction *domain.Transaction
	Entries     []domain.LedgerEntry
	EventType   string
	Payload     []byte
}

type LedgerTx interface {
	LockWallets(ctx context.Context, ids ...uuid.UUID) (map[uuid.UUID]domain.Wallet, error)
	FindByIdempotencyKey(ctx context.Context, userID uuid.UUID, key string) (*domain.Transaction, error)
	Record(ctx context.Context, journal Journal) error
}

type TxManager interface {
	WithinTx(ctx context.Context, fn func(LedgerTx) error) error
}
