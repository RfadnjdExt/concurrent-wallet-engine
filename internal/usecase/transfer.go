package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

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

type TransferResult struct {
	Transaction domain.Transaction
	Replayed    bool
}

type TransferService struct {
	tx TxManager
}

func NewTransferService(tx TxManager) *TransferService {
	return &TransferService{tx: tx}
}

func (s *TransferService) Transfer(ctx context.Context, in TransferInput) (TransferResult, error) {
	amount, err := domain.ParseAmount(in.Amount)
	if err != nil {
		return TransferResult{}, err
	}
	if in.SourceWalletID == in.DestinationWalletID || !validKey(in.IdempotencyKey) {
		return TransferResult{}, domain.ErrInvalidRequest
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "TRANSFER|%s|%s|%s",
		in.SourceWalletID, in.DestinationWalletID, amount.StringFixed(domain.MoneyScale)))
	hash := hex.EncodeToString(sum[:])

	var result TransferResult
	err = s.tx.WithinTx(ctx, func(tx LedgerTx) error {
		wallets, err := tx.LockWallets(ctx, in.SourceWalletID, in.DestinationWalletID)
		if err != nil {
			return err
		}

		existing, err := tx.FindByIdempotencyKey(ctx, in.UserID, in.IdempotencyKey)
		if err != nil {
			return err
		}
		if existing != nil {
			if existing.RequestHash != hash {
				return domain.ErrIdempotencyConflict
			}
			result = TransferResult{Transaction: *existing, Replayed: true}
			return nil
		}

		src, srcOK := wallets[in.SourceWalletID]
		dst, dstOK := wallets[in.DestinationWalletID]
		switch {
		case !srcOK || !dstOK:
			return domain.ErrWalletNotFound
		case src.UserID == nil || *src.UserID != in.UserID:
			return domain.ErrForbidden
		case src.AccountType != domain.UserAccount || dst.AccountType != domain.UserAccount:
			return domain.ErrInvalidRequest
		case src.Currency != dst.Currency:
			return domain.ErrCurrencyMismatch
		case src.Balance.LessThan(amount):
			return domain.ErrInsufficientFunds
		}

		t := domain.Transaction{
			ID:              uuid.New(),
			InitiatorUserID: in.UserID,
			IdempotencyKey:  in.IdempotencyKey,
			RequestHash:     hash,
			Type:            domain.Transfer,
			Amount:          amount,
			Currency:        src.Currency,
		}
		if err := tx.InsertTransaction(ctx, &t); err != nil {
			return err
		}

		srcBalance := src.Balance.Sub(amount)
		dstBalance := dst.Balance.Add(amount)
		if err := tx.InsertEntries(ctx,
			domain.LedgerEntry{TransactionID: t.ID, WalletID: src.ID, Direction: domain.Debit, Amount: amount, BalanceAfter: srcBalance},
			domain.LedgerEntry{TransactionID: t.ID, WalletID: dst.ID, Direction: domain.Credit, Amount: amount, BalanceAfter: dstBalance},
		); err != nil {
			return err
		}
		if err := tx.UpdateBalance(ctx, src.ID, srcBalance); err != nil {
			return err
		}
		if err := tx.UpdateBalance(ctx, dst.ID, dstBalance); err != nil {
			return err
		}

		payload, err := json.Marshal(map[string]string{
			"transaction_id":        t.ID.String(),
			"source_wallet_id":      src.ID.String(),
			"destination_wallet_id": dst.ID.String(),
			"amount":                amount.StringFixed(domain.MoneyScale),
			"currency":              t.Currency,
		})
		if err != nil {
			return err
		}
		if err := tx.InsertOutbox(ctx, t.ID, "transfer.completed", payload); err != nil {
			return err
		}

		result = TransferResult{Transaction: t}
		return nil
	})
	if err != nil {
		return TransferResult{}, err
	}
	return result, nil
}

func validKey(key string) bool {
	if len(key) < 8 || len(key) > 128 {
		return false
	}
	for _, r := range key {
		if r < '!' || r > '~' {
			return false
		}
	}
	return true
}
