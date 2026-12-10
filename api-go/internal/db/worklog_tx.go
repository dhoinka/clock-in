package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// WithWorklogTx serializes operations that read or change the balance checkpoint.
func WithWorklogTx(ctx context.Context, pool *pgxpool.Pool, run func(*Queries) error) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		queries := New(tx)
		if err := queries.lockWorklog(ctx); err != nil {
			return fmt.Errorf("lock worklog: %w", err)
		}
		return run(queries)
	})
}

// lockWorklog serializes worklog mutations and balance recalculations.
// The caller must hold a transaction until the work is finished.
func (q *Queries) lockWorklog(ctx context.Context) error {
	if _, err := q.LockSnapshot(ctx); !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err := q.EnsureSnapshot(ctx); err != nil {
		return err
	}
	_, err := q.LockSnapshot(ctx)
	return err
}
