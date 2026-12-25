package usecase

import (
	"context"

	"github.com/google/uuid"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
)

type TransferInput struct {
	UserID              uuid.UUID
	SourceWalletID      uuid.UUID
	DestinationWalletID uuid.UUID
	Amount              string
	IdempotencyKey      string
}

func (s *LedgerService) Transfer(ctx context.Context, in TransferInput) (PostingResult, error) {
	return s.post(ctx, posting{
		kind:     domain.Transfer,
		userID:   in.UserID,
		debitID:  in.SourceWalletID,
		creditID: in.DestinationWalletID,
		amount:   in.Amount,
		key:      in.IdempotencyKey,
		validate: func(source, destination domain.Wallet) error {
			if !owns(in.UserID, source) {
				return domain.ErrForbidden
			}
			if source.AccountType != domain.UserAccount || destination.AccountType != domain.UserAccount {
				return domain.ErrInvalidRequest
			}
			return nil
		},
	})
}
