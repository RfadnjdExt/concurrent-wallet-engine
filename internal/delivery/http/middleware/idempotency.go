package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"time"

	"github.com/gofiber/fiber/v2"
)

const processingTTL = 30 * time.Second

var keyPattern = regexp.MustCompile(`^[!-~]{8,128}$`)

type Store interface {
	Reserve(ctx context.Context, key string, value []byte, ttl time.Duration) (existing []byte, reserved bool, err error)
	Save(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
}

type record struct {
	Hash   string `json:"hash"`
	Status int    `json:"status"`
	Body   []byte `json:"body,omitempty"`
}

func Idempotency(store Store, ttl time.Duration) fiber.Handler {
	return func(c *fiber.Ctx) error {
		key := c.Get("X-Idempotency-Key")
		if !keyPattern.MatchString(key) {
			return fail(c, fiber.StatusBadRequest, "X-Idempotency-Key must be 8-128 visible characters")
		}
		redisKey := fmt.Sprintf("idem:%v:%s", c.Locals(UserIDKey), key)
		sum := sha256.Sum256(append([]byte(c.Method()+" "+c.Path()+"\n"), c.Body()...))
		current := record{Hash: hex.EncodeToString(sum[:])}

		ctx, cancel := context.WithTimeout(c.UserContext(), 2*time.Second)
		defer cancel()
		pending, err := json.Marshal(current)
		if err != nil {
			return err
		}
		existing, reserved, err := store.Reserve(ctx, redisKey, pending, processingTTL)
		if err != nil {
			log.Printf("idempotency reserve: %v", err)
			return fail(c, fiber.StatusServiceUnavailable, "idempotency store unavailable")
		}
		if !reserved {
			return replay(c, existing, current.Hash)
		}

		if err := c.Next(); err != nil {
			release(store, redisKey)
			return err
		}

		current.Status = c.Response().StatusCode()
		if current.Status >= 500 || current.Status == fiber.StatusConflict {
			release(store, redisKey)
			return nil
		}
		current.Body = c.Response().Body()
		done, err := json.Marshal(current)
		if err != nil {
			return err
		}
		saveCtx, saveCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer saveCancel()
		if err := store.Save(saveCtx, redisKey, done, ttl); err != nil {
			log.Printf("idempotency save: %v", err)
		}
		return nil
	}
}

func replay(c *fiber.Ctx, raw []byte, hash string) error {
	var saved record
	if err := json.Unmarshal(raw, &saved); err != nil {
		return err
	}
	if saved.Hash != hash {
		return fail(c, fiber.StatusUnprocessableEntity, "idempotency key reused with a different request")
	}
	if saved.Status == 0 {
		c.Set(fiber.HeaderRetryAfter, "1")
		return fail(c, fiber.StatusConflict, "request with this key is still being processed")
	}
	c.Set("Idempotent-Replayed", "true")
	c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
	return c.Status(saved.Status).Send(saved.Body)
}

func release(store Store, key string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := store.Delete(ctx, key); err != nil {
		log.Printf("idempotency release: %v", err)
	}
}

func fail(c *fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(fiber.Map{"error": message})
}
