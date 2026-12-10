package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/dhoinka/clock-in/api-go/internal/events"
	"github.com/dhoinka/clock-in/api-go/internal/httpapi"
	"github.com/dhoinka/clock-in/api-go/internal/settings"
	"github.com/dhoinka/clock-in/api-go/internal/worklog"
	migrations "github.com/dhoinka/clock-in/api-go/sql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, logger); err != nil {
		logger.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}

	timeZone := os.Getenv("TIME_ZONE")
	if timeZone == "" {
		timeZone = "Europe/Berlin"
	}
	location, err := time.LoadLocation(timeZone)
	if err != nil {
		return fmt.Errorf("load TIME_ZONE: %w", err)
	}

	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		// pgx errors may include the connection string.
		return errors.New("invalid DATABASE_URL")
	}
	pool, err := pgxpool.NewWithConfig(startup, config)
	if err != nil {
		return fmt.Errorf("open database pool: %w", err)
	}
	defer pool.Close()
	if err := pool.Ping(startup); err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	cancel()
	migrationCtx, stopMigration := context.WithTimeout(ctx, time.Minute)
	err = migrations.Up(migrationCtx, pool)
	stopMigration()
	if err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}

	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer listener.Close()

	e := httpapi.New(logger, location)
	queries := db.New(pool)
	transact := func(ctx context.Context, run func(db.WorklogQueries) error) error {
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			q := queries.WithTx(tx)
			// Hold the snapshot row lock through commit to serialize balance updates.
			_, err := q.LockSnapshot(ctx)
			if errors.Is(err, pgx.ErrNoRows) {
				if err := q.EnsureSnapshot(ctx); err != nil {
					return fmt.Errorf("initialize worklog snapshot: %w", err)
				}
				_, err = q.LockSnapshot(ctx)
			}
			if err != nil {
				return fmt.Errorf("lock worklog snapshot: %w", err)
			}
			return run(q)
		})
	}
	worklog.Register(e, queries, transact, location)
	events.Register(e, queries, transact)
	settings.Register(e, queries, transact)
	server := &http.Server{
		Handler:           e,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       time.Minute,
	}

	result := make(chan error, 1)
	go func() { result <- server.Serve(listener) }()
	logger.Info("API listening", "address", listener.Addr().String(), "time_zone", location.String())
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return fmt.Errorf("shut down HTTP server: %w", err)
		}
		return nil
	}
}
