// Package testdb provisions isolated PostgreSQL schemas for integration tests.
package testdb

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Open loads the baseline schema into an isolated PostgreSQL namespace.
func Open(t testing.TB) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("CLOCK_IN_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set CLOCK_IN_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	schema := loadSchema(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("open PostgreSQL pool: %v", err)
	}
	t.Cleanup(admin.Close)
	name := "clock_in_test_" + strings.ToLower(rand.Text())
	identifier := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		t.Fatalf("create PostgreSQL test schema: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Errorf("drop PostgreSQL test schema: %v", err)
		}
	})

	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("configure PostgreSQL test pool: %v", err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = name
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatalf("open isolated PostgreSQL test pool: %v", err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, string(schema)); err != nil {
		t.Fatalf("load PostgreSQL test schema: %v", err)
	}
	return pool
}

func loadSchema(t testing.TB) []byte {
	t.Helper()
	directory, err := os.Getwd()
	if err != nil {
		t.Fatalf("find working directory: %v", err)
	}
	for {
		schema, err := os.ReadFile(filepath.Join(directory, "sql", "schema.sql"))
		if err == nil {
			return schema
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("read PostgreSQL schema: %v", err)
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			t.Fatal("could not find sql/schema.sql in the module")
		}
		directory = parent
	}
}
