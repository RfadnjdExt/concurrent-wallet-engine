package domain

import (
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type (
	Direction       string
	TransactionType string
)

const (
	Debit  Direction = "DEBIT"
	Credit Direction = "CREDIT"

	TopUp    TransactionType = "TOPUP"
	Transfer TransactionType = "TRANSFER"
	Payment  TransactionType = "PAYMENT"
	Reversal TransactionType = "REVERSAL"
)

var (
	ErrInsufficientFunds   = errors.New("insufficient funds")
	ErrInvalidRequest      = errors.New("invalid request")
	ErrWalletNotFound      = errors.New("wallet not found")
	ErrForbidden           = errors.New("wallet does not belong to user")
	ErrCurrencyMismatch    = errors.New("currency mismatch")
	ErrIdempotencyConflict = errors.New("idempotency key reused with a different request")
	ErrBusy                = errors.New("ledger busy, retry with the same idempotency key")
)

type AccountType string

const (
	UserAccount     AccountType = "USER"
	MerchantAccount AccountType = "MERCHANT"
	SystemAccount   AccountType = "SYSTEM"
)

type Wallet struct {
	ID            uuid.UUID
	UserID        *uuid.UUID
	AccountType   AccountType
	NormalBalance Direction
	Currency      string
	Balance       decimal.Decimal
	UpdatedAt     time.Time
}

type Transaction struct {
	ID              uuid.UUID
	InitiatorUserID uuid.UUID
	IdempotencyKey  string
	RequestHash     string
	Type            TransactionType
	Amount          decimal.Decimal
	Currency        string
	CreatedAt       time.Time
}

type LedgerEntry struct {
	TransactionID uuid.UUID
	WalletID      uuid.UUID
	Direction     Direction
	Amount        decimal.Decimal
	BalanceAfter  decimal.Decimal
}

var SystemCashWalletID = uuid.MustParse("00000000-0000-0000-0000-000000000001")
