package migrations

import (
	"context"
	"embed"
	"fmt"
	"hash/fnv"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var files embed.FS

// Up applies all pending schema migrations to the pool's configured schema.
func Up(ctx context.Context, pool *pgxpool.Pool) error {
	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer db.Close()

	var schema string
	if err := db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
		return fmt.Errorf("resolve migration schema: %w", err)
	}
	// Independent schemas can migrate concurrently, while replicas sharing a schema cannot.
	lockID := fnv.New64a()
	_, _ = lockID.Write([]byte("clock-in/goose/" + schema))
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockID(int64(lockID.Sum64())))
	if err != nil {
		return fmt.Errorf("configure migration lock: %w", err)
	}
	dir, err := fs.Sub(files, "migrations")
	if err != nil {
		return fmt.Errorf("open embedded migrations: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, dir, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("configure migrations: %w", err)
	}
	if err := adoptLiquibase(ctx, db, int64(lockID.Sum64())); err != nil {
		return fmt.Errorf("adopt Liquibase database: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}
