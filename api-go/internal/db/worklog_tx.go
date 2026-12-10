package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// WithWorklogTx serializes operations that read or change the balance checkpoint.
func (s *postgresStore) WithWorklogTx(ctx context.Context, run func(WorklogQueries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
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
