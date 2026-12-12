# Clock In API in Go

This service implements the worklog, events, and settings API using Echo v5, sqlc with pgx, and plain-text logs to stdout through Go’s standard `log` package. The Angular proxy already strips the `/api` prefix before forwarding requests to the backend.

## Run locally

Use Go 1.25 or newer and PostgreSQL. On startup, Goose applies the embedded SQL migrations before the API listens. Empty databases and existing Goose databases use the normal migration path.

For the Kotlin transition, startup recognizes the Liquibase changesets `1-single-user-baseline` and `2-persist-holidays`. It validates the business tables, records Goose baseline version 1 and clears the snapshot pointer in a single transaction. Liquibase metadata remains in place. Subsequent startups skip adoption. See the [deployment instructions](../README.md#upgrading-from-kotlin).

At startup and daily at 03:00 in `TIME_ZONE`, the API imports missing nationwide and Rheinland-Pfalz holidays from Spiketime as read-only events. It checks the current and next years and backfills worklog history. Startup waits up to 10 seconds for holidays. Failed years are retried on the next import. Requests use stored events only.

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
- `internal/holidays` imports public holidays at startup and daily.
- `internal/db` contains generated sqlc queries and the handwritten `Store` in `store.go`.

Echo handlers validate requests and map responses. Domain services own business rules and transactions. Inside `store.WithTx`, use the callback’s `*db.Queries` for all database calls, including balance recalculation and snapshot changes.

## Development

```sh
sqlc generate
go test ./...
```

Add new numbered SQL migrations under `sql/migrations/` rather than editing applied migrations. sqlc reads those same files. Unit tests run without PostgreSQL. Set `TEST_DATABASE_URL` to run the full suite, including persistence, API and rollback tests. Use a test database where the role can create schemas. Each test creates and drops its own schema.

```sh
TEST_DATABASE_URL=postgres://localhost/clock_in_test go test -count=1 ./...
```
