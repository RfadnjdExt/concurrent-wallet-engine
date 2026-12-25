package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"
	"time"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/config"
	httpdelivery "github.com/RfadnjdExt/concurrent-wallet-engine/internal/delivery/http"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/delivery/http/handler"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/delivery/http/middleware"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/repository/kafka"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/repository/postgres"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/repository/redis"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/usecase"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := postgres.NewPool(ctx, cfg.DatabaseURL, cfg.DBMaxConns)
	if err != nil {
		return err
	}
	defer db.Close()

	rdb := redis.NewClient(cfg.RedisAddr)
	defer rdb.Close()

	publisher := kafka.NewPublisher(cfg.KafkaBrokers, cfg.KafkaTopic)
	defer publisher.Close()

	relayDone := make(chan struct{})
	go func() {
		defer close(relayDone)
		usecase.NewOutboxRelay(postgres.NewOutbox(db), publisher).Run(ctx)
	}()
	defer func() {
		stop()
		<-relayDone
	}()

	app := httpdelivery.NewRouter(map[string]httpdelivery.Check{
		"postgres": db.Ping,
		"redis":    func(ctx context.Context) error { return rdb.Ping(ctx).Err() },
	})

	if cfg.DevAuth {
		log.Print("WARNING: ENABLE_DEV_AUTH trusts the X-User-ID header, local development only")
		ledger := usecase.NewLedgerService(postgres.NewTxManager(db))
		idempotent := middleware.Idempotency(redis.NewIdempotencyStore(rdb), cfg.IdemTTL)
		app.Post("/transfer", middleware.DevAuth, idempotent, handler.Transfer(ledger))
		app.Post("/topup", middleware.DevAuth, idempotent, handler.TopUp(ledger))
		app.Post("/payment", middleware.DevAuth, idempotent, handler.Payment(ledger))
	}

	errCh := make(chan error, 1)
	go func() { errCh <- app.Listen(":" + cfg.Port) }()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		return app.ShutdownWithTimeout(10 * time.Second)
	}
}
