package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
)

type Outbox struct {
	pool *pgxpool.Pool
}

func NewOutbox(pool *pgxpool.Pool) *Outbox {
	return &Outbox{pool: pool}
}

func (o *Outbox) ProcessBatch(ctx context.Context, limit int, publish func([]domain.OutboxEvent) error) (int, error) {
	processed := 0
	err := pgx.BeginFunc(ctx, o.pool, func(tx pgx.Tx) error {
		var leader bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtext(current_schema() || ':outbox_relay'))`).Scan(&leader); err != nil {
			return err
		}
		if !leader {
			return nil
		}

		rows, err := tx.Query(ctx, `
            SELECT id, transaction_id, event_type, payload
              FROM outbox_events
             WHERE published_at IS NULL
             ORDER BY id
             LIMIT $1`, limit)
		if err != nil {
			return err
		}
		events, err := pgx.CollectRows(rows, pgx.RowToStructByPos[domain.OutboxEvent])
		if err != nil || len(events) == 0 {
			return err
		}

		if err := publish(events); err != nil {
			return err
		}

		ids := make([]int64, len(events))
		for i, e := range events {
			ids[i] = e.ID
		}
		if _, err := tx.Exec(ctx, `UPDATE outbox_events SET published_at = now() WHERE id = ANY($1)`, ids); err != nil {
			return err
		}
		processed = len(events)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return processed, nil
}
