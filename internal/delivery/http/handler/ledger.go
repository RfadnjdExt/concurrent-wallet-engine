package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/delivery/http/middleware"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/usecase"
)

type Ledger interface {
	Transfer(ctx context.Context, in usecase.TransferInput) (usecase.PostingResult, error)
	TopUp(ctx context.Context, in usecase.TopUpInput) (usecase.PostingResult, error)
	Payment(ctx context.Context, in usecase.PaymentInput) (usecase.PostingResult, error)
}

var statuses = []struct {
	err    error
	status int
}{
	{domain.ErrInvalidAmount, fiber.StatusBadRequest},
	{domain.ErrInvalidRequest, fiber.StatusBadRequest},
	{domain.ErrForbidden, fiber.StatusForbidden},
	{domain.ErrWalletNotFound, fiber.StatusNotFound},
	{domain.ErrInsufficientFunds, fiber.StatusUnprocessableEntity},
	{domain.ErrCurrencyMismatch, fiber.StatusUnprocessableEntity},
	{domain.ErrIdempotencyConflict, fiber.StatusUnprocessableEntity},
	{domain.ErrBusy, fiber.StatusServiceUnavailable},
}

type transferRequest struct {
	SourceWalletID      uuid.UUID `json:"source_wallet_id"`
	DestinationWalletID uuid.UUID `json:"destination_wallet_id"`
	Amount              string    `json:"amount"`
}

type topUpRequest struct {
	WalletID uuid.UUID `json:"wallet_id"`
	Amount   string    `json:"amount"`
}

type paymentRequest struct {
	SourceWalletID   uuid.UUID `json:"source_wallet_id"`
	MerchantWalletID uuid.UUID `json:"merchant_wallet_id"`
	Amount           string    `json:"amount"`
}

func Transfer(ledger Ledger) fiber.Handler {
	return handle(func(ctx context.Context, userID uuid.UUID, key string, body transferRequest) (usecase.PostingResult, error) {
		return ledger.Transfer(ctx, usecase.TransferInput{
			UserID: userID, IdempotencyKey: key, Amount: body.Amount,
			SourceWalletID: body.SourceWalletID, DestinationWalletID: body.DestinationWalletID,
		})
	})
}

func TopUp(ledger Ledger) fiber.Handler {
	return handle(func(ctx context.Context, userID uuid.UUID, key string, body topUpRequest) (usecase.PostingResult, error) {
		return ledger.TopUp(ctx, usecase.TopUpInput{
			UserID: userID, IdempotencyKey: key, Amount: body.Amount, WalletID: body.WalletID,
		})
	})
}

func Payment(ledger Ledger) fiber.Handler {
	return handle(func(ctx context.Context, userID uuid.UUID, key string, body paymentRequest) (usecase.PostingResult, error) {
		return ledger.Payment(ctx, usecase.PaymentInput{
			UserID: userID, IdempotencyKey: key, Amount: body.Amount,
			SourceWalletID: body.SourceWalletID, MerchantWalletID: body.MerchantWalletID,
		})
	})
}

func handle[T any](run func(context.Context, uuid.UUID, string, T) (usecase.PostingResult, error)) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var body T
		decoder := json.NewDecoder(bytes.NewReader(c.Body()))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&body); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid JSON body"})
		}
		userID, ok := c.Locals(middleware.UserIDKey).(uuid.UUID)
		if !ok {
			return c.SendStatus(fiber.StatusUnauthorized)
		}

		ctx, cancel := context.WithTimeout(c.UserContext(), 8*time.Second)
		defer cancel()
		result, err := run(ctx, userID, c.Get("X-Idempotency-Key"), body)
		if err != nil {
			return writeError(c, err)
		}

		if result.Replayed {
			c.Set("Idempotent-Replayed", "true")
		}
		t := result.Transaction
		return c.Status(fiber.StatusCreated).JSON(fiber.Map{
			"transaction_id": t.ID,
			"type":           t.Type,
			"amount":         t.Amount.StringFixed(domain.MoneyScale),
			"currency":       t.Currency,
			"created_at":     t.CreatedAt.UTC(),
		})
	}
}

func writeError(c *fiber.Ctx, err error) error {
	for _, m := range statuses {
		if errors.Is(err, m.err) {
			return c.Status(m.status).JSON(fiber.Map{"error": m.err.Error()})
		}
	}
	log.Printf("ledger: %v", err)
	return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "internal error"})
}
