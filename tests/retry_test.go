//go:build integration

package tests

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/usecase"
)

type retryBusy struct {
	next usecase.TxManager
}

func (r retryBusy) WithinTx(ctx context.Context, fn func(usecase.LedgerTx) error) error {
	var err error
	for range 20 {
		err = r.next.WithinTx(ctx, fn)
		var pgErr *pgconn.PgError
		deadlock := errors.As(err, &pgErr) && pgErr.Code == "40P01"
		if deadlock || !errors.Is(err, domain.ErrBusy) {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
	return err
}
