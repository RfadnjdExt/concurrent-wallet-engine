package usecase

import (
	"context"

	"github.com/google/uuid"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
)

type TopUpInput struct {
	UserID         uuid.UUID
	WalletID       uuid.UUID
	Amount         string
	IdempotencyKey string
}

func (s *LedgerService) TopUp(ctx context.Context, in TopUpInput) (PostingResult, error) {
	return s.post(ctx, posting{
		kind:     domain.TopUp,
		userID:   in.UserID,
		debitID:  domain.SystemCashWalletID,
		creditID: in.WalletID,
		amount:   in.Amount,
		key:      in.IdempotencyKey,
		validate: func(_, wallet domain.Wallet) error {
			if !owns(in.UserID, wallet) {
				return domain.ErrForbidden
			}
			if wallet.AccountType != domain.UserAccount {
				return domain.ErrInvalidRequest
			}
			return nil
		},
	})
}
