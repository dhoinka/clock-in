package testsupport

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	migrations "github.com/dhoinka/clock-in/api-go/sql"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Postgres creates an isolated schema and removes it when the test ends.
func Postgres(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "clock_test_" + strings.ToLower(rand.Text())
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	if err := migrations.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

func Store(t *testing.T) *db.Store {
	t.Helper()
	store := db.NewStore(Postgres(t))
	if err := store.EnsureSnapshot(t.Context()); err != nil {
		t.Fatal(err)
	}
	return store
}
