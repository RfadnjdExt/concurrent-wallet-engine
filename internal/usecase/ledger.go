package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
)

type PostingResult struct {
	Transaction domain.Transaction
	Replayed    bool
}

type LedgerService struct {
	tx TxManager
}

func NewLedgerService(tx TxManager) *LedgerService {
	return &LedgerService{tx: tx}
}

type posting struct {
	kind     domain.TransactionType
	userID   uuid.UUID
	debitID  uuid.UUID
	creditID uuid.UUID
	amount   string
	key      string
	validate func(debit, credit domain.Wallet) error
}

func (s *LedgerService) post(ctx context.Context, p posting) (PostingResult, error) {
	amount, err := domain.ParseAmount(p.amount)
	if err != nil {
		return PostingResult{}, err
	}
	if p.debitID == p.creditID || !validKey(p.key) {
		return PostingResult{}, domain.ErrInvalidRequest
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%s|%s|%s",
		p.kind, p.debitID, p.creditID, amount.StringFixed(domain.MoneyScale)))
	hash := hex.EncodeToString(sum[:])

	var result PostingResult
	err = s.tx.WithinTx(ctx, func(tx LedgerTx) error {
		wallets, err := tx.LockWallets(ctx, p.debitID, p.creditID)
		if err != nil {
			return err
		}

		existing, err := tx.FindByIdempotencyKey(ctx, p.userID, p.key)
		if err != nil {
			return err
		}
		if existing != nil {
			if existing.RequestHash != hash {
				return domain.ErrIdempotencyConflict
			}
			result = PostingResult{Transaction: *existing, Replayed: true}
			return nil
		}

		debit, debitOK := wallets[p.debitID]
		credit, creditOK := wallets[p.creditID]
		if !debitOK || !creditOK {
			return domain.ErrWalletNotFound
		}
		if err := p.validate(debit, credit); err != nil {
			return err
		}
		if debit.Currency != credit.Currency {
			return domain.ErrCurrencyMismatch
		}

		debitBalance := apply(debit, domain.Debit, amount)
		creditBalance := apply(credit, domain.Credit, amount)
		if debitBalance.IsNegative() || creditBalance.IsNegative() {
			return domain.ErrInsufficientFunds
		}

		t := domain.Transaction{
			ID:              uuid.New(),
			InitiatorUserID: p.userID,
			IdempotencyKey:  p.key,
			RequestHash:     hash,
			Type:            p.kind,
			Amount:          amount,
			Currency:        debit.Currency,
		}
		payload, err := json.Marshal(map[string]string{
			"transaction_id":        t.ID.String(),
			"source_wallet_id":      debit.ID.String(),
			"destination_wallet_id": credit.ID.String(),
			"amount":                amount.StringFixed(domain.MoneyScale),
			"currency":              t.Currency,
		})
		if err != nil {
			return err
		}
		if err := tx.Record(ctx, Journal{
			Transaction: &t,
			Entries: []domain.LedgerEntry{
				{TransactionID: t.ID, WalletID: debit.ID, Direction: domain.Debit, Amount: amount, BalanceAfter: debitBalance},
				{TransactionID: t.ID, WalletID: credit.ID, Direction: domain.Credit, Amount: amount, BalanceAfter: creditBalance},
			},
			EventType: strings.ToLower(string(p.kind)) + ".completed",
			Payload:   payload,
		}); err != nil {
			return err
		}

		result = PostingResult{Transaction: t}
		return nil
	})
	if err != nil {
		return PostingResult{}, err
	}
	return result, nil
}

func apply(w domain.Wallet, direction domain.Direction, amount decimal.Decimal) decimal.Decimal {
	if w.NormalBalance == direction {
		return w.Balance.Add(amount)
	}
	return w.Balance.Sub(amount)
}

func owns(userID uuid.UUID, w domain.Wallet) bool {
	return w.UserID != nil && *w.UserID == userID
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
