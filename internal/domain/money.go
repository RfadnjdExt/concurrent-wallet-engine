package domain

import (
	"errors"

	"github.com/shopspring/decimal"
)

const MoneyScale = 4

var (
	ErrInvalidAmount = errors.New("invalid amount")
	maxAmount        = decimal.RequireFromString("999999999999999.9999")
)

func ParseAmount(s string) (decimal.Decimal, error) {
	if len(s) == 0 || len(s) > 32 {
		return decimal.Zero, ErrInvalidAmount
	}
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' {
			return decimal.Zero, ErrInvalidAmount
		}
	}
	d, err := decimal.NewFromString(s)
	if err != nil || !d.IsPositive() || d.GreaterThan(maxAmount) || !d.Equal(d.Truncate(MoneyScale)) {
		return decimal.Zero, ErrInvalidAmount
	}
	return d, nil
}
