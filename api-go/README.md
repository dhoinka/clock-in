# Clock In API in Go

This service implements the worklog, events, and settings API using Echo v5, sqlc with pgx, and structured JSON logs through `log/slog`. The Angular proxy already strips the `/api` prefix before forwarding requests to the backend.

## Run locally

Use Go 1.25 or newer and a PostgreSQL database that already has the Kotlin API's Liquibase schema. The service reads persisted holidays from the same events table. Holiday synchronization and development seed jobs are outside this port.

From `api-go/`:

```sh
export DATABASE_URL='postgres://postgres:password@localhost:5432/postgres'
go run .
```

`HTTP_ADDR` defaults to `:8080`. `CLOCK_IN_TIME_ZONE` defaults to `Europe/Berlin`, matching the Kotlin API, and controls today's date and wall-clock timestamps. Set it to the same zone used by the existing Kotlin deployment.

## Code layout

- `internal/events` owns event ranges, editing rules, and read-only holidays.
- `internal/worklog` owns clock actions, entries, monthly workdays, and balance checkpoints.
- `internal/settings` owns the work schedule and its defaults. Worklog uses those settings to classify days and calculate balances.

Each domain registers its Echo routes and uses the shared sqlc queries in `internal/db`.

## Development

```sh
sqlc generate
go test ./...
```

The SQL schema supplied to sqlc describes the existing database. It is an input to code generation. For PostgreSQL integration tests, set `CLOCK_IN_TEST_DATABASE_URL` to a test database where the connecting role can create and drop isolated schemas.
