package usecase

import (
	"context"

	"github.com/google/uuid"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
)

type PaymentInput struct {
	UserID           uuid.UUID
	SourceWalletID   uuid.UUID
	MerchantWalletID uuid.UUID
	Amount           string
	IdempotencyKey   string
}

func (s *LedgerService) Payment(ctx context.Context, in PaymentInput) (PostingResult, error) {
	return s.post(ctx, posting{
		kind:     domain.Payment,
		userID:   in.UserID,
		debitID:  in.SourceWalletID,
		creditID: in.MerchantWalletID,
		amount:   in.Amount,
		key:      in.IdempotencyKey,
		validate: func(source, merchant domain.Wallet) error {
			if !owns(in.UserID, source) {
				return domain.ErrForbidden
			}
			if source.AccountType != domain.UserAccount || merchant.AccountType != domain.MerchantAccount {
				return domain.ErrInvalidRequest
			}
			return nil
		},
	})
}
