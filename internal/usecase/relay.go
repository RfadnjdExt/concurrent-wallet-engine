package usecase

import (
	"context"
	"log"
	"time"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
)

const (
	relayBatch      = 100
	relayInterval   = 500 * time.Millisecond
	relayMaxBackoff = 10 * time.Second
	publishTimeout  = 10 * time.Second
)

type Outbox interface {
	ProcessBatch(ctx context.Context, limit int, publish func([]domain.OutboxEvent) error) (int, error)
}

type Publisher interface {
	Publish(ctx context.Context, events []domain.OutboxEvent) error
}

type OutboxRelay struct {
	outbox    Outbox
	publisher Publisher
}

func NewOutboxRelay(outbox Outbox, publisher Publisher) *OutboxRelay {
	return &OutboxRelay{outbox: outbox, publisher: publisher}
}

func (r *OutboxRelay) Flush(ctx context.Context) (int, error) {
	return r.outbox.ProcessBatch(ctx, relayBatch, func(events []domain.OutboxEvent) error {
		publishCtx, cancel := context.WithTimeout(ctx, publishTimeout)
		defer cancel()
		return r.publisher.Publish(publishCtx, events)
	})
}

func (r *OutboxRelay) Run(ctx context.Context) {
	wait := relayInterval
	for ctx.Err() == nil {
		n, err := r.Flush(ctx)
		switch {
		case err != nil:
			log.Printf("outbox relay: %v (retry in %s)", err, wait)
		case n == relayBatch:
			wait = relayInterval
			continue
		default:
			wait = relayInterval
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if err != nil {
			wait = min(wait*2, relayMaxBackoff)
		}
	}
}
