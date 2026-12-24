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

type Transferer interface {
	Transfer(ctx context.Context, in usecase.TransferInput) (usecase.TransferResult, error)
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

func Transfer(service Transferer) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var body struct {
			SourceWalletID      uuid.UUID `json:"source_wallet_id"`
			DestinationWalletID uuid.UUID `json:"destination_wallet_id"`
			Amount              string    `json:"amount"`
		}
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
		result, err := service.Transfer(ctx, usecase.TransferInput{
			UserID:              userID,
			SourceWalletID:      body.SourceWalletID,
			DestinationWalletID: body.DestinationWalletID,
			Amount:              body.Amount,
			IdempotencyKey:      c.Get("X-Idempotency-Key"),
		})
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
	log.Printf("transfer: %v", err)
	return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "internal error"})
}
