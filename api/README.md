# Clock In API in Go

This service implements the worklog, events, and settings API using Echo v5, sqlc with pgx, and structured JSON logs through `log/slog`. The Angular proxy already strips the `/api` prefix before forwarding requests to the backend.

## Run locally

Use Go 1.25 or newer and PostgreSQL. On startup, Goose applies the embedded SQL migrations before the API listens. Begin with an empty database or one already managed by Goose.

At startup the API imports missing nationwide and Rheinland-Pfalz holidays from Spiketime as read-only events. It checks the current and next years and backfills worklog history. Startup waits up to 10 seconds for holidays. Failed years are retried on the next startup. Requests use stored events only.

From `api/`:

```sh
export DATABASE_URL='postgres://postgres:password@localhost:5432/postgres'
go run ./cmd/clock-in
```

`HTTP_ADDR` defaults to `:8080`. `TIME_ZONE` defaults to `Europe/Berlin`, matching the Kotlin API, and controls today's date and wall-clock timestamps. Set it to the same zone used by the existing Kotlin deployment.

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

Add new numbered SQL migrations under `sql/migrations/` rather than editing applied migrations. sqlc reads those same files. The Go unit tests do not require PostgreSQL. Set `TEST_DATABASE_URL` to include the holiday import integration test, which creates and drops an isolated schema.
