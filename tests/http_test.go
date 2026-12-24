//go:build integration

package tests

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/delivery/http/handler"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/delivery/http/middleware"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/repository/redis"
)

func TestTransferEndpointIsIdempotent(t *testing.T) {
	pool, svc := setup(t)
	a, b := newAccount(t, pool, "100"), newAccount(t, pool, "1")

	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}
	rdb := redis.NewClient(addr)
	t.Cleanup(func() { rdb.Close() })
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("redis unavailable: %v", err)
	}
	app := fiber.New()
	app.Post("/transfer", middleware.DevAuth,
		middleware.Idempotency(redis.NewIdempotencyStore(rdb), time.Minute), handler.Transfer(svc))

	send := func(key, amount string) (int, string, bool) {
		body := `{"source_wallet_id":"` + a.wallet.String() + `","destination_wallet_id":"` + b.wallet.String() + `","amount":"` + amount + `"}`
		req := httptest.NewRequest(http.MethodPost, "/transfer", strings.NewReader(body))
		req.Header.Set("X-User-ID", a.user.String())
		req.Header.Set("X-Idempotency-Key", key)
		res, err := app.Test(req, 10000)
		if err != nil {
			t.Error(err)
			return 0, "", false
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(out), res.Header.Get("Idempotent-Replayed") == "true"
	}

	key := uuid.NewString()
	concurrently(20, func(int) {
		if status, body, _ := send(key, "10"); status != http.StatusCreated && status != http.StatusConflict {
			t.Errorf("status=%d body=%s", status, body)
		}
	})

	status, first, replayed := send(key, "10")
	_, second, _ := send(key, "10")
	if status != http.StatusCreated || !replayed || first != second {
		t.Errorf("status=%d replayed=%v first=%s second=%s", status, replayed, first, second)
	}
	if status, _, _ := send(key, "20"); status != http.StatusUnprocessableEntity {
		t.Errorf("reused key status=%d, want 422", status)
	}
	if status, _, _ := send("short", "10"); status != http.StatusBadRequest {
		t.Errorf("bad key status=%d, want 400", status)
	}
	if status, _, _ := send(uuid.NewString(), "1000"); status != http.StatusUnprocessableEntity {
		t.Errorf("insufficient status=%d, want 422", status)
	}
	assertBalance(t, pool, a, "90")
	assertConsistent(t, pool, 1)
}
