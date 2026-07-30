# Backend Engineering Guide — Go

How we build, run, and change Go HTTP services. This is the written form of the
`modern-golang` skill. The same rules apply to new services and to changes in existing
ones; in existing code they're applied incrementally, not as a rewrite.

Frontend counterpart: [FRONTEND-REACTJS.md](FRONTEND-REACTJS.md). Instrumentation, metrics,
tracing and alerting: [OBSERVABILITY.md](OBSERVABILITY.md).

**Contents**

1. [Non-negotiables](#1-non-negotiables)
2. [Stack](#2-stack)
3. [Architecture](#3-architecture)
4. [Three run modes](#4-three-run-modes)
5. [Patterns](#5-patterns)
6. [How to add things](#6-how-to-add-things)
7. [Testing](#7-testing)
8. [How to change existing code](#8-how-to-change-existing-code)
9. [Anti-patterns](#9-anti-patterns)
10. [Review checklist](#10-review-checklist)

---

## 1. Non-negotiables

- **`context.Context` first parameter** on anything doing I/O. Cancellation and timeouts
  must be real, not decorative.
- **Errors wrap, never get swallowed.** `fmt.Errorf("...: %w", err)`, `errors.Is/As`,
  `errors.Join`. Sentinel errors on domain boundaries.
- **The consumer declares the interface.** Ports live in `usecase`, next to the code that
  calls them. Small interfaces, 1–3 methods.
- **Accept interfaces, return structs.**
- **`log/slog`** for logging, with the request-scoped logger in context. No global logger.
- **No DI framework.** Constructors and explicit wiring in `main`.
- **No panic in library code.** Panic only for programmer error at startup.
- **`domain` imports only stdlib.** No `pgtype`, no HTTP, no generated code.
- **Generated code is never edited** — `sqlc` and `oapi-codegen` output is committed but
  regenerated via `make generate`; CI verifies it's current.
- **Tests are table-driven and run with `-race`.** Fakes are hand-written.
- **Three run modes** ship with every service (section 4).

---

## 2. Stack

| Concern | Choice | Note |
|---|---|---|
| Routing | **stdlib `net/http`** | Go 1.22+ `ServeMux`: `mux.HandleFunc("GET /orders/{id}", h)` |
| Logging | **`log/slog`** | stdlib since 1.21 |
| Postgres driver | **`pgx/v5`** | pool via `pgxpool` |
| Queries | **`sqlc`** | you write SQL, it generates typed Go |
| Migrations | **`golang-migrate`** | SQL files, embedded, applied at startup |
| API contract | **OpenAPI, spec-first** | `oapi-codegen` → types + server interface |
| Validation | **manual `Validate() error`** | no tags, no reflection |
| Config | **struct + `os.Getenv`** | one place, fail fast at startup |
| Tests | `testing`, `go-cmp`, `testcontainers-go` | no assertion library in new code |
| Lint | **`golangci-lint`** | plus `go vet`, `-race` |
| Tools | **`go tool` in `go.mod`** | replaces the old `tools.go` pattern (Go 1.24+) |

### What comes from stdlib

Reaching for a library here is a downgrade. `net/http` has understood methods and path
wildcards since 1.22, so a third-party router now buys mostly middleware sugar at the cost
of ecosystem compatibility. `log/slog` covers structured logging. `errors` covers wrapping
and matching. `slices`/`maps` cover the helpers people used to vendor.

One exception worth stating: never use `http.DefaultClient` in service code — it has no
timeout, so one slow dependency hangs your goroutines.

### Why manual validation

Tag-based validators move rules into strings the compiler can't check, need reflection at
runtime, and stop at "this field is non-empty" — cross-field and conditional rules end up
in Go anyway, so you maintain two systems. A `Validate() error` method is greppable,
testable, debuggable, and `errors.Join` reports every problem at once instead of the first.

### Why sqlc over an ORM

You write the SQL, so there are no invisible queries and no surprise N+1. Schema drift
becomes a compile error rather than a production incident, because `sqlc.yaml` points at
the migrations directory — a migration that no longer matches the queries fails
`make generate`.

---

## 3. Architecture

```
cmd/api/main.go              wiring + graceful shutdown; the only place that sees all layers
internal/
  domain/                    entities, value objects, domain errors — stdlib only
  usecase/
    order/
      service.go             application logic
      ports.go               Repository, PaymentGateway, TxManager — interfaces
  adapter/
    http/                    handlers, router, middleware, DTO ↔ domain, error mapping
      api/gen.go             oapi-codegen output
    postgres/                sqlc output + port implementations
    inmem/                   in-memory port implementations — this IS the mock run mode
  infra/                     config, logger, pgx pool, migration runner
api/openapi.yaml             the contract, hand-written, source of truth
db/query/                    SQL for sqlc
migrations/                  golang-migrate .up.sql / .down.sql + embed.go
```

### Import rules

| Package | May import | Must not import |
|---|---|---|
| `domain` | stdlib only | anything else in the project |
| `usecase` | `domain` | `adapter`, `infra`, any driver |
| `adapter/*` | `usecase`, `domain`, `infra` | other adapters |
| `infra` | stdlib + drivers | `usecase`, `adapter`, `domain` |
| `cmd/api` | everything | — |

`internal/` isn't decoration — it makes these packages unimportable from outside the
module, so the boundary is enforced by the toolchain rather than by review. The rule people
break first is adapters importing each other: an HTTP handler reaching into
`adapter/postgres` for "just one query" collapses the whole structure.

### The two rules that keep layering from becoming ceremony

Layered Go goes wrong predictably: one entity ends up in four shapes (sqlc row, domain
struct, request DTO, response DTO) and half the codebase becomes mapping. Two rules contain
that:

1. **Ports are declared in `usecase`, by the code that calls them.** This is both the
   dependency-inversion rule and plain Go idiom, which is why it costs nothing here.
2. **Mapping happens in exactly two places:** the repository (sqlc row ↔ domain) and the
   handler (DTO ↔ domain). A mapper anywhere else means a layer is leaking.

If a layer only forwards calls without adding rules, validation, or translation, delete it.

### Domain errors

```go
var (
	ErrNotFound         = errors.New("not found")
	ErrConflict         = errors.New("conflict")
	ErrInvalid          = errors.New("invalid")
	ErrAlreadyCancelled = fmt.Errorf("order already cancelled: %w", ErrConflict)
	ErrCannotCancelPaid = fmt.Errorf("cannot cancel a paid order: %w", ErrConflict)
)
```

Wrapping specific errors around a general one lets `adapter/http` map on the category
(`errors.Is(err, domain.ErrConflict)` → 409) while logs keep the specific cause. New domain
errors then need no change to the HTTP mapping.

### Rules live on entities

```go
func (o *Order) Cancel() error {
	switch o.Status {
	case StatusCancelled:
		return fmt.Errorf("order %s: %w", o.ID, ErrAlreadyCancelled)
	case StatusPaid:
		return fmt.Errorf("order %s: %w", o.ID, ErrCannotCancelPaid)
	}
	o.Status = StatusCancelled
	return nil
}
```

Rules about a single entity belong on the entity — every caller gets them for free. The
usecase orchestrates: transaction boundaries, sequencing, cross-entity rules.

### Transactions without leaking pgx

The transaction boundary belongs to the usecase, but `usecase` must not see `pgx.Tx`. The
implementation carries the transaction in the context; repositories pick it up if present:

```go
type TxManager interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}
```

`inmem.TxManager.WithinTx` just calls `fn(ctx)` — mock mode has no transactions, and
nothing above notices.

### Wiring

`main` is the only place with a `switch` on run mode:

```go
switch cfg.AppMode {
case config.ModeMock:
	orders, txm = inmem.NewOrderRepository(inmem.SeedOrders()), inmem.TxManager{}
default:
	orders, txm = postgres.NewOrderRepository(pool), postgres.NewTxManager(pool)
}
```

If that switch appears anywhere else, a layer has learned something it shouldn't know.

---

## 4. Three run modes

| | Mock | Local | Prod |
|---|---|---|---|
| Command | `make mock-api` | `make dev` | `make prod` |
| `APP_MODE` | `mock` | `local` | `production` |
| Repositories | `adapter/inmem` | `adapter/postgres` | `adapter/postgres` |
| Database | none | Postgres in Compose | Postgres in Compose / managed |
| Migrations | skipped | at startup | at startup |
| Reload | `go run` | `air` in the container | none |
| Answers | "does the API shape work?" | "do SQL and the contract hold?" | "does the artifact work?" |

Why all three: mock mode keeps work moving when Postgres, a queue, or a third-party sandbox
is unavailable, and it makes handler tests fast and deterministic. Local mode is the only
honest check of SQL and migrations — an in-memory repo happily accepts rows the real schema
rejects (missing NOT NULL, violated unique index, wrong enum). Prod mode catches what exists
only in a real build: a missing env var, CGO accidentally enabled so the binary won't run in
a static image, migrations failing against an empty database, an image with no CA
certificates.

### Mode 1 — mock

Not a mocking framework: a second implementation of the same ports, selected by one branch
in `main`. That's the concrete payoff of declaring ports in `usecase`.

The fake must return the same domain errors as the real repository. A fake returning
`nil, nil` for a missing row produces a service that works in mock mode and panics in
production. Seed data is deterministic — fixed IDs and timestamps, so mock mode is demoable
and testable.

**Rule: a port change updates both implementations in the same commit.** The compiler
enforces signature parity; behavior parity is on you.

### Mode 2 — local with real Postgres

Compose starts Postgres and the service; the service applies migrations at startup and
`air` rebuilds on file change. Source is bind-mounted; the Go module and build caches are
named volumes so rebuilds stay fast.

Migrations are *created* with the `migrate/migrate` image (no local CLI install, no build
tags) but *applied* by the service binary. One application path means the schema can't
differ between a laptop and production.

When Docker file-watching is slow on macOS: `make db` at the root, then
`cd apps/api && make run` — Postgres in Docker, service on the host.

Commands are split deliberately: the root `Makefile` owns anything spanning containers
(`dev`, `prod`, `db`, `logs-*`, `psql`), and `apps/api/Makefile` owns the service itself
(`run`, `run-mock`, `generate`, `test`, `migrate-create`). Root targets that address one app
are named for it — `mock-api`, `logs-api`.

### Mode 3 — production

Multi-stage build: `golang:1.25-alpine` compiles a static binary, `distroless/static` runs
it as non-root. No shell, no package manager, no source.

The service is **not published to the host**. It runs as N replicas behind the nginx edge
(`infra/nginx`), which load-balances across them with `least_conn`, applies rate limiting,
and forwards `X-Request-ID`. Only the edge binds a port — the same shape as a deployment
behind an ingress. Rescale with `make prod-scale n=<N>`; nginx resolves the `api` hostname
once at startup, so that target restarts it afterwards.

Every replica runs migrations at startup, which is safe: golang-migrate takes a Postgres
advisory lock, so the replicas serialize and only one migrates.

```dockerfile
RUN CGO_ENABLED=0 GOOS=linux go build \
      -trimpath \
      -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
      -o /out/api ./cmd/api
```

`CGO_ENABLED=0` is what makes the binary run in a static image at all; `-trimpath` keeps
build paths out of it; the `-X` flags put version and commit into `/healthz`, which is how
you tell what's actually deployed.

Unlike a frontend bundle, nothing is baked in at compile time — Go reads env at startup, so
one image serves every environment natively. What this mode verifies is that the service
**fails loudly** on missing config rather than starting broken.

### Config

Read **once, at startup, in one place**. Scattered `os.Getenv` calls mean a typo surfaces
as a runtime nil hours later. Errors are **accumulated with `errors.Join`**, so a fresh
deployment reports every missing variable at once instead of one per restart.

```go
if cfg.AppMode != ModeMock {
	cfg.DatabaseURL = os.Getenv("DATABASE_URL")
	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required unless APP_MODE=mock"))
	}
}
```

`main` exits non-zero before opening any port. A service that starts with broken config and
fails on the first request is worse than one that never starts — the orchestrator marks it
healthy.

### Env files

| File | Committed | Purpose |
|---|---|---|
| `.env.example` | yes | every supported variable, documented |
| `.env.mock` | yes | `APP_MODE=mock`, no DSN |
| `.env.docker.example` | yes | template for Compose values |
| `.env.docker` | **no** | real DB password, image tags, ports |
| `.env` | **no** | personal local overrides |

Compose runs with `--env-file .env.docker` so it can't silently pick up a different `.env`.
Production values come from the orchestrator's secret store, never from a file in the image.

### CI

```yaml
- run: make generate && git diff --exit-code   # generated code must be committed and current
- run: golangci-lint run
- run: go test -race -count=1 ./...
- run: go test -race -count=1 -tags=integration ./...
- run: docker build -f docker/Dockerfile -t api:${{ github.sha }} .
```

The `git diff --exit-code` is what keeps `sqlc` and `oapi-codegen` output honest: hand-edited
generated code, or a changed query without regeneration, fails CI instead of production.

---

## 5. Patterns

### Router

```go
mux := http.NewServeMux()
mux.HandleFunc("GET /api/orders", oh.List)
mux.HandleFunc("POST /api/orders", oh.Create)
mux.HandleFunc("GET /api/orders/{id}", oh.Get)
mux.HandleFunc("POST /api/orders/{id}/cancel", oh.Cancel)

mux.HandleFunc("GET /healthz", health)     // liveness: process is up
mux.HandleFunc("GET /readyz", ready(db))   // readiness: dependencies reachable

return middleware.Chain(mux,
	middleware.RequestID, middleware.Logging(log),
	middleware.Recovery(log), middleware.Timeout(30*time.Second))
```

Liveness and readiness are separate on purpose: a failing readiness probe should take the
instance out of the load balancer, a failing liveness probe restarts it. One endpoint for
both causes restart loops whenever the database blips.

Middleware is a plain `func(http.Handler) http.Handler` — no framework needed.

### Handler

Decode, validate, call the usecase, translate. Nothing else.

```go
func decode[T interface{ Validate() error }](r *http.Request) (T, error) {
	var v T
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, fmt.Errorf("malformed json: %w", domain.ErrInvalid)
	}
	if err := v.Validate(); err != nil {
		return v, err
	}
	return v, nil
}
```

`MaxBytesReader` caps the body so a large upload can't exhaust memory;
`DisallowUnknownFields` turns a client's typo into a 400 instead of a silently ignored
field. The generic constraint means a DTO without `Validate()` doesn't compile.

### Validation

```go
func (r CreateOrderRequest) Validate() error {
	var errs []error
	if r.CustomerID == "" {
		errs = append(errs, FieldError{"customer_id", "required"})
	}
	if r.TotalKopecks <= 0 {
		errs = append(errs, FieldError{"total_kopecks", "must be positive"})
	}
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %w", domain.ErrInvalid, errors.Join(errs...))
}
```

Wrapping in `domain.ErrInvalid` lets the error mapper return 400 without knowing what a
`FieldError` is, while `errors.As` can still dig out the field list for the response body.

### Error mapping

One place turns domain errors into HTTP; handlers never pick status codes.

```go
switch {
case errors.Is(err, domain.ErrNotFound):
	status = http.StatusNotFound
case errors.Is(err, domain.ErrInvalid):
	status = http.StatusBadRequest
case errors.Is(err, domain.ErrConflict):
	status = http.StatusConflict
case errors.Is(err, context.DeadlineExceeded):
	status = http.StatusGatewayTimeout
}
```

Responses use RFC 9457 problem+json. The 5xx branch logs and returns nothing specific:
internal errors often contain a query, a host, or a driver message, and none of that
belongs in a response.

### Context

First parameter, always `ctx`, never stored in a struct. Context values are for
request-scoped metadata only — request ID, logger, auth subject, transaction handle —
never for dependencies. Keys are unexported types (`type ctxKey struct{}`), never bare
strings.

Middleware puts a logger carrying the request ID into the context, so every log line down
the stack correlates without threading a logger through every signature.

### Concurrency

Every goroutine needs an owner who can stop it and observe its error.

```go
g, ctx := errgroup.WithContext(ctx)
g.SetLimit(8)                      // bound the fan-out
for i, id := range ids {
	g.Go(func() error {
		o, err := s.repo.ByID(ctx, id)
		if err != nil {
			return fmt.Errorf("enrich %s: %w", id, err)
		}
		out[i] = *o                // distinct index: no mutex needed
		return nil
	})
}
return g.Wait()
```

`SetLimit` matters — unbounded fan-out over a request-sized slice is how a service exhausts
its connection pool under load.

### SQL

```sql
-- name: ListOrders :many
SELECT * FROM orders
WHERE (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;
```

`sqlc.narg` gives a genuinely nullable filter, which is how you avoid building SQL by string
concatenation for optional filters — the pattern that produces injection bugs.

Always `LIMIT` a list endpoint; index anything in `WHERE` or `ORDER BY`; money as `int64`
minor units, never `float`.

### Migrations

`//go:embed` can't reference paths outside its own package, so the embed declaration lives
in `migrations/embed.go` and is imported from `infra/migrate`:

```go
package migrations

//go:embed *.sql
var FS embed.FS
```

```go
if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
	return fmt.Errorf("migrate up: %w", err)
}
```

`ErrNoChange` is the normal case on restart and must not be treated as failure.

Every `up` gets a real `down`. Destructive changes use expand-then-contract across releases
(add column → backfill → switch reads → drop old). `CREATE INDEX CONCURRENTLY` can't run
inside a transaction, so it needs its own migration file.

### Graceful shutdown

```go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
defer stop()

srv := &http.Server{
	Addr:              cfg.HTTPAddr,
	Handler:           router,
	ReadHeaderTimeout: 5 * time.Second,   // without this, slowloris ties up connections
}

g, gctx := errgroup.WithContext(ctx)
g.Go(func() error {
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
})
g.Go(func() error {
	<-gctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
})
return g.Wait()
```

The shutdown context is deliberately `context.Background()`, not `gctx` — `gctx` is already
cancelled at that point, and draining in-flight requests needs a live context.

---

## 6. How to add things

**A new endpoint** — the order matters, because the contract comes first:

1. Add the operation to `api/openapi.yaml`.
2. `make generate` — oapi-codegen produces types and the server interface.
3. Add the DTOs and their `Validate() error` in `adapter/http`.
4. Add the usecase method; add the port method to `ports.go` if new persistence is needed.
5. Write the SQL in `db/query/`, `make generate`, implement the port in `adapter/postgres`.
6. Implement the same port in `adapter/inmem` **in the same change**.
7. Handler: decode → `Validate()` → call usecase → map domain error to status.

**A new domain error** — sentinel in `domain/errors.go`, mapped in `adapter/http/errors.go`.

**A new migration** — `make migrate-create name=add_orders_index`, write both `up` and
`down`. A migration without a working `down` is not reviewable.

**A new external client** — port in `usecase/<domain>/ports.go`, real implementation in
`adapter/<name>`, fake in `adapter/inmem`.

---

## 7. Testing

| Layer | How | Dependencies |
|---|---|---|
| `domain` | plain table tests | none |
| `usecase` | table tests with `adapter/inmem` fakes | none |
| `adapter/http` | `httptest` against the real router | none |
| `adapter/postgres` | integration tests, `testcontainers-go` | Docker |

Everything except the repository layer runs with no Docker and no network, which keeps
`make test` to a few seconds. Repository tests are tagged `integration` and run separately.

Table tests use a **map**, not a slice: the name is the key, so there's no `name` field to
keep in sync, and Go's random map order surfaces tests that accidentally depend on each
other.

Compare errors with `errors.Is`, never by string — a test asserting on message text breaks
the moment someone adds context to a wrapped error, which is exactly the change you want
people making freely.

Fakes come from `adapter/inmem`, the same code powering mock run mode, so they're exercised
constantly and can't rot. Generated mocks earn their place only for wide interfaces where
call-order assertions matter. To test a specific failure, embed the fake and override one
method:

```go
type failingRepo struct{ order.Repository }

func (failingRepo) Save(context.Context, *domain.Order) error {
	return errors.New("db is down")
}
```

HTTP tests exercise the real router, not the handler function — routing, middleware and
error mapping are where most handler bugs live.

Repository tests run the **real migrations** against a testcontainer, which is the point:
it tests the schema and the queries together, the pair in-memory fakes can never check.

For concurrent code, `testing/synctest` (stable in Go 1.25) runs a goroutine bubble with a
fake clock, so backoff and timeout logic is tested instantly and deterministically. The
alternative — real `time.Sleep` — is slow and flaky on loaded CI, which is why sleep-based
tests get deleted rather than fixed.

Conventions: `package x_test` for external tests, `go-cmp` for struct diffs, `t.Parallel()`
in subtests, `t.Context()` for automatic cancellation, `-count=1` so a stale cache can't
report a pass, no assertion library in new code.

---

## 8. How to change existing code

### Modernization order

Each step makes the next safer and cheaper:

1. **Tooling** — `golangci-lint`, `go vet`, `-race` in CI, pin the Go version. No product
   risk, and it reveals how big the problem is.
2. **The three run modes** — early, because it's what makes everything after verifiable.
3. **Context and errors** — thread `ctx` end to end, replace string errors with `%w`
   wrapping, introduce sentinels. Unlocks timeouts, cancellation and honest error mapping
   at once.
4. **Logging** — `logrus`/`zap` → `log/slog`.
5. **Routing** — third-party router → stdlib, if it's only doing method and path matching.
6. **Data access** — hand-written `database/sql` or an ORM → `sqlc` + `pgx`, one query set
   at a time. Usually the largest single win in both bugs and line count.
7. **Layering** — extract `domain` first (no dependencies, moves cleanly), then ports, then
   adapters. File moves as their own commit.
8. **Contract** — `api/openapi.yaml` + `oapi-codegen` once handlers are stable.

### Migration notes

- **`database/sql` → sqlc:** column-order mismatches and the forgotten `rows.Err()` check —
  the two most common `database/sql` bugs — stop being possible.
- **ORM → sqlc:** migrate query by query behind the repository interface. Start with what
  shows up in slow-query logs; those are usually what the ORM was generating badly, so you
  get a performance win to justify the work.
- **Global `db`/logger → constructor injection:** globals are why the service can't be
  tested without a database and can't run in mock mode. Mechanical, and unblocks everything
  else.
- **Fat handler → usecase:** three independently reviewable steps — extract to an
  unexported function, move it to `usecase/<domain>`, then introduce the port.

### Rules

- **Consistency beats local correctness.** Finish the package or don't start it.
- **One concern per commit.** File moves, renames and behavior changes stay separate.
- **Migrate what you're already touching.** Rewriting an untouched package is unpaid risk.
- **Delete on the way past.** In Go an unnecessary abstraction costs more than duplicated
  code — the language is built for the latter.
- **Behavior change gets a test**, named after the bug.
- **Never edit generated code.** Change the query or the spec and regenerate.

---

## 9. Anti-patterns

| Smell | Instead |
|---|---|
| `interface{}` / `any` in signatures | concrete types, or a small typed interface |
| Interface declared next to its only implementation | declare it in `usecase`, where it's called |
| `pgtype.Text` or `sql.NullString` in the domain | map at the repository boundary |
| Error strings compared as text | sentinel errors + `errors.Is` |
| `context.TODO()` in production paths | thread the real context |
| `panic` on a bad request | return a domain error |
| Global `db`, global logger, `init()` wiring | constructor parameters, wired in `main` |
| Goroutine started with no way to stop it | `errgroup` + context, or don't start it |
| `time.Sleep` in tests | `testing/synctest`, or a channel |
| Generated mocks for a 2-method interface | hand-written fake in `adapter/inmem` |
| Business rules inside the handler | usecase; the handler only translates |
| Migration with an empty `down` | write the real rollback |
| `http.DefaultClient` | an `http.Client` with an explicit timeout |

---

## 10. Review checklist

- [ ] `ctx` threaded through every I/O call; no `context.TODO()` in production paths
- [ ] Errors wrapped with `%w`; compared with `errors.Is/As`, never by string
- [ ] Domain errors mapped to HTTP in one place; handlers don't pick status codes
- [ ] Interfaces declared in `usecase`, next to the caller
- [ ] No driver types (`pgtype`, `sql.Null*`) above the repository
- [ ] Both `postgres` and `inmem` implementations updated together
- [ ] Migration has a working `down`; destructive changes use expand-then-contract
- [ ] List endpoints have `LIMIT`; new `WHERE`/`ORDER BY` columns are indexed
- [ ] Every goroutine has an owner that can cancel it and observe its error
- [ ] Generated code regenerated and committed (`make generate && git diff --exit-code`)
- [ ] Tests table-driven, `-race` clean, no `time.Sleep`
- [ ] Config read once at startup; the service fails loudly on missing required values
- [ ] All three run modes still work
