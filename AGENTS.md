# Clock In Contributor Guide

## Repository layout

- `api/`: Kotlin, Spring Boot, Gradle, PostgreSQL, and Liquibase.
- `web/`: Angular and TypeScript frontend.
- `docker-compose.yml`: published web/API images, PostgreSQL, and Caddy routing for the integrated stack.
- `.github/workflows/build.yml`: main-branch build, test, image publishing, and package cleanup.

## Current product behavior

- The application is a single-user, unauthenticated worklog. Access control belongs at the deployment boundary.
- The bookings table is the canonical history view. The calendar view at `/calendar` provides a monthly overview of events and holidays, allowing events to be booked and edited using the shared booking event dialog.
- A table row represents one date and can contain standard time entries, correction entries, holidays, and overlapping all-day events.
- Events are created and edited from the bookings table and calendar view. Supported user-facing event types are `vacation`, `sick`, and `other`; newly created events have status `new`.
- Event ranges are inclusive. Their API dates use ISO `yyyy-MM-dd`, while time-entry timestamps use ISO local date-time values.

## Commands

Run backend commands from `api/`:

```bash
./gradlew test
./gradlew clean build
./gradlew bootRun
```

Run frontend commands from `web/`:

```bash
npm ci
npm test -- --watch=false
npm run build
npm run lint
```

The frontend development server runs on port 4200 and proxies `/api/**` to the backend on port 8080, stripping the `/api` prefix.

Run the complete local stack from the repository root:

```bash
docker compose up -d
```

## Kotlin and Spring Boot conventions

Write straightforward Kotlin that reviewers can follow without knowing specialized idioms. When two solutions work equally well, choose the one that needs less explanation.

- Use Java 25 and follow the existing Kotlin and Spring patterns.
- Use four spaces for indentation, PascalCase for types, and camelCase for functions and properties.
- Declare return types for non-private functions that return a value. Use block bodies for non-trivial functions.
- Use named arguments when positional values are ambiguous. Give lambda parameters meaningful names and extract complex lambdas into named functions.

### Control flow and collections

- Prefer ordinary `if`, `when`, and loops. Use early returns to reduce nesting. Avoid non-local returns and complex labeled returns.
- Never nest or chain scope functions. Keep control flow explicit and reserve `apply` for straightforward object configuration.
- Keep `map` and `filter` transformations short and free of side effects. Name intermediate results when a chain becomes hard to follow.
- Prefer a `for` loop for branching, mutation, or side effects. Use sequences only when lazy evaluation has a concrete benefit.

### Nullability and state

- Prefer non-nullable types. Declare nullability explicitly at Java boundaries and handle missing values where they enter the application.
- Never use `!!` or silently substitute defaults for unexpected nulls. Use `lateinit` only when a framework requires it.
- Prefer `val` and read-only collection interfaces. Keep mutable state private and avoid mutable global state.
- Keep property getters cheap and free of I/O. Use a named function for expensive work.
- Prefer domain types over maps or tuples. Use data classes for values and sealed interfaces for closed sets of alternatives.

### Architecture and dependencies

- Inject Spring dependencies through the primary constructor. Use `private val` for dependencies used by instance methods.
- Keep HTTP handling in controllers, business rules in services, and database access in repositories.
- Use Kotlin data classes for request and response DTOs. Keep persistence entities out of API responses.
- Prefer composition over inheritance. Introduce interfaces, generic abstractions, or additional layers only for a concrete need.
- Prefer ordinary member functions when they suffice. Avoid custom DSLs, infix functions, and operator overloads.

### Errors and concurrency

- Catch specific exceptions where recovery is possible. Preserve causes when wrapping failures. Never catch `Throwable` or silently convert failures to null or empty collections.
- Prefer explicit exception handling over `runCatching`. Use ordinary conditionals for expected business decisions.
- Keep simple request-response operations synchronous. Introduce coroutines or reactive streams only for a concrete requirement.
- If coroutines are needed, use structured concurrency, make dispatcher changes explicit, and propagate cancellation. Never use `GlobalScope` or call `runBlocking` in services.

### Backend project rules

- The main packages remain `com.gloomstone.clockin.worklog` and `com.gloomstone.clockin.shared`.
- The application is intentionally single-user and unauthenticated. Do not add accounts, identities, roles, tenant keys, or ownership filters to worklog resources.
- Use the typed exceptions in `com.gloomstone.clockin.shared.exception`; do not expose internal exception details in API responses.
- Keep exception-handler methods in readable block form. Unexpected exceptions must be logged with their stack trace before returning a generic HTTP 500 response.
- Keep JSON field names aligned between Kotlin DTOs and TypeScript contracts. In particular, the event all-day field is `allDay` and must not be sent as `null`.
- Event mutations must invalidate the balance snapshot because events affect whether dates count as workdays.
- Treat the snapshot as a cached balance checkpoint. Invalidate it before changing a date at or before the checkpoint, recalculate balances, and advance it to the latest calculated day. A snapshot must never move backwards or preserve an edited checkpoint balance.
- Treat the current Liquibase changelog as the baseline schema for fresh installations. For future database changes, add new change sets rather than rewriting that baseline.
- Compose credentials are development-only dummies. Production values must come from operator-managed environment variables.

### Backend testing

- Test observable behavior with explicit setup. Prefer real implementations when practical. Never weaken assertions to make a test pass.
- Integration tests use Spring Boot, MockMvc, and an H2 database.
- MockMvc integration tests call endpoints without authentication.
- Add regression coverage for snapshot invalidation/advancement whenever a change can affect historical balances.

## Angular and TypeScript conventions

- Follow `web/.editorconfig` with two-space indentation and single quotes in TypeScript.
- Use PascalCase for types and classes, camelCase for members and functions, and kebab-case for filenames such as `booking-event-dialog.component.ts`.
- Keep TypeScript strict. Use `unknown` for untyped values and narrow them before use. Avoid `any`.
- Use standalone Angular components, signals for local state, and native template control flow (`@if`, `@for`, and `@switch`).
- Prefer `inject()`, reactive forms, and `input()`/`output()` over decorator-based equivalents.
- Keep components focused and use `ChangeDetectionStrategy.OnPush`.
- Use `computed()` for values derived from signals. Mark signal fields `readonly` so their references stay stable.
- Track `@for` items by a stable key such as an event ID or a calendar date.
- Keep HTTP calls in typed services under `core/services` and shared API contracts in `core/models`.
- Keep feature-specific components and their tests together under `features/`. Reuse UI components from `shared/components/`.

### Frontend project rules

- Keep bookings table data loading coordinated: workdays, ranged events, and holidays are fetched together for the selected month.
- Use the existing event badge colors and Lucide icons (`umbrella`, `heart-pulse`, and `sparkles`) consistently.
- Do not render untrusted content with `innerHTML`.
- Preserve keyboard navigation, visible focus, semantic markup, and WCAG AA contrast.

## Change discipline

- Explain necessary deviations from these conventions. Fix warnings and analysis findings instead of suppressing them to pass a build.
- Keep changes scoped to the request and preserve unrelated worktree changes.
- Do not change dependency versions or lockfiles unless the task explicitly requires it.
- Add or update tests for behavior changes, then run the relevant component suite.
- For cross-component API changes, verify both the backend contract and the frontend consumer.
- Run `git diff --check` before handing work back.
