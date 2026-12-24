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

var ErrInsufficientFunds = errors.New("insufficient funds")

type Wallet struct {
	ID            uuid.UUID
	UserID        *uuid.UUID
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
