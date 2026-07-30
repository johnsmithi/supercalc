---
name: modern-golang
description: Build and evolve Go HTTP REST services the modern way — layered/clean architecture (domain → usecase → adapter), stdlib net/http routing, sqlc + pgx for Postgres, golang-migrate, spec-first OpenAPI via oapi-codegen, log/slog, manual DTO validation, table-driven tests with testcontainers, and the three mandatory run modes (in-memory mocks, local with real Postgres via Docker, production via distroless Docker) including Dockerfiles, Makefile and env files. Use this skill whenever the user scaffolds a new Go service, adds an endpoint/handler/usecase/repository to an existing Go codebase, asks how to structure, refactor, or modernize Go code, chooses Go libraries, writes SQL queries or migrations for a Go service, or sets up run/Docker/env configuration for a backend — even when they only say "backend", "API", "service", "handler", "goroutine", or name a file like `main.go`, `go.mod`, or `*_test.go`, and even if they never say the word "Go" or "Golang".
---

# Modern Go Backend Development

This skill defines how a Go HTTP service should be built, structured, run, and changed.
It applies to new services and to changes in existing ones — in existing code it gets
applied incrementally, not as a rewrite.

Two things matter most and are easy to get wrong:

1. **Every service ships three run modes** (in-memory mocks / real Postgres via Docker /
   production via Docker). This is what keeps work unblocked when the DB or a dependency
   is unavailable, and what makes "works on my machine" impossible.
   See [Three run modes](#three-run-modes).
2. **The dependency rule is one-way: `domain ← usecase ← adapter`.** `main` is the only
   place that knows about everything. See [Architecture](#architecture).

## Non-negotiables

- **`context.Context` first parameter** on anything doing I/O. Cancellation and timeouts
  must be real, not decorative.
- **Errors wrap, never get swallowed.** `fmt.Errorf("...: %w", err)`, `errors.Is/As`,
  `errors.Join` for accumulating. Sentinel errors on domain boundaries.
- **The consumer declares the interface.** Ports live in `usecase`, next to the code that
  calls them — not next to the implementation. Small interfaces, 1–3 methods.
- **Accept interfaces, return structs.**
- **`log/slog`** for logging, structured, with the request-scoped logger in context. No
  logrus, no zap, no global logger.
- **No DI framework.** Constructors and explicit wiring in `main`.
- **No panic in library code.** Panic only for programmer error at startup.
- **The domain package imports only stdlib.** No `pgtype`, no HTTP, no generated code.
- **Generated code is generated, never edited** — `sqlc`, `oapi-codegen` output is
  committed but regenerated via `make generate`.
- **Tests are table-driven, run with `-race`.** Fakes hand-written, not generated.

## The stack

| Concern | Choice | Note |
|---|---|---|
| Routing | **stdlib `net/http`** | Go 1.22+ `ServeMux`: `mux.HandleFunc("GET /orders/{id}", h)` |
| Logging | **`log/slog`** | stdlib since 1.21 |
| Postgres driver | **`pgx/v5`** | pool via `pgxpool` |
| Queries | **`sqlc`** | you write SQL, it generates typed Go |
| Migrations | **`golang-migrate`** | SQL files, embedded via `//go:embed`, applied at startup |
| API contract | **OpenAPI, spec-first** | `oapi-codegen` → types + server interface |
| Validation | **manual `Validate() error` on DTOs** | no tags, no reflection |
| Config | **struct + `os.Getenv` in `infra/config`** | fail fast at startup, report all missing at once |
| Tests | stdlib `testing`, `go-cmp`, `testcontainers-go` | no testify assertions in new code |
| Lint | **`golangci-lint`** | plus `go vet`, `-race` |
| Tools | **`go tool` directive in `go.mod`** | replaces the old `tools.go` pattern (Go 1.24+) |
| Observability | `slog` + OpenTelemetry | add when there's somewhere to send it |

Install commands, config files and reasoning: `references/libraries.md`.

## Architecture

```
cmd/api/main.go              wiring + graceful shutdown; the only place that sees all layers
internal/
  domain/                    entities, value objects, domain errors — imports stdlib only
    order.go
    errors.go
  usecase/
    order/
      service.go             application logic
      ports.go               OrderRepository, PaymentGateway, TxManager — interfaces
  adapter/
    http/                    handlers, router, middleware, DTO ↔ domain
      api/gen.go             oapi-codegen output
    postgres/                sqlc output + port implementations
      sqlcgen/
    inmem/                   in-memory port implementations — this IS the mock run mode
  infra/                     plumbing with no business knowledge
    config/  logger/  postgres/  migrate/
api/openapi.yaml             the contract, hand-written, source of truth
db/query/                    SQL for sqlc
migrations/                  golang-migrate .up.sql / .down.sql
```

Dependency direction: `domain ← usecase ← adapter`, with `infra` off to the side (pure
plumbing, imported by `main` and adapters). Nothing points back up.

### The two rules that keep layering from becoming ceremony

Layered Go goes wrong in a predictable way: one entity ends up existing in four shapes
(sqlc row, domain struct, request DTO, response DTO) and half the codebase becomes
mapping. Two rules contain that:

1. **Ports are declared in `usecase`, by the code that calls them.** This is both the
   clean-architecture dependency-inversion rule and plain Go idiom, which is why it costs
   nothing here.
2. **Mapping happens in exactly two places:** the repository (sqlc row ↔ domain) and the
   handler (DTO ↔ domain). A mapper anywhere else means a layer is leaking.

If a layer only forwards calls without adding rules, validation, or translation, delete
it. A usecase method that is one line calling the repository is a sign the entity has no
behavior yet — that's fine, but don't build a package around it.

Full walkthrough: `references/architecture.md`.

## Three run modes

| Mode | Command | Dependencies | Answers |
|---|---|---|---|
| **Mock** | `make run-mock` | none — `adapter/inmem` implements the ports | "does the API shape work?" |
| **Local** | `make dev` | Postgres in Compose, migrations on start, live reload | "do the queries and contract hold?" |
| **Prod** | `make prod` | distroless image, config from env | "does the artifact work?" |

This is where layering pays for itself: mock mode is not a mocking framework, it is a
different implementation of the same ports, selected by one branch in `main`:

```go
var orders order.Repository
switch cfg.AppMode {
case config.ModeMock:
    orders = inmem.NewOrderRepository(inmem.SeedOrders())
default:
    orders = postgres.NewOrderRepository(pool)
}
```

Why all three: mock mode keeps work moving when Postgres, a queue, or a third-party
sandbox is down, and it makes handler tests fast and deterministic. Local mode is the only
honest check of SQL and migrations — an in-memory repo will happily accept data the real
schema rejects. Prod mode catches what only exists in a real build: missing env at
startup, CGO accidentally enabled, migrations that fail on an empty database, a binary
that can't resolve DNS in a scratch image.

Details, Docker, Makefile, env layout: `references/run-modes.md`.

## How to add things

**A new endpoint** — the order matters, because the contract comes first:

1. Add the operation to `api/openapi.yaml`.
2. `make generate` — oapi-codegen produces types and the server interface.
3. Add the request/response DTOs and their `Validate() error` in `adapter/http`.
4. Add the usecase method in `usecase/<domain>/service.go`; add the port method to
   `ports.go` if new persistence is needed.
5. Write the SQL in `db/query/`, `make generate`, implement the port in
   `adapter/postgres`.
6. Implement the same port in `adapter/inmem` **in the same change** — otherwise mock
   mode silently rots.
7. Handler: decode → `Validate()` → call usecase → map domain error to status.

**A new domain error** — declare the sentinel in `domain/errors.go`, map it in
`adapter/http/errors.go`. Handlers never construct status codes from strings.

**A new migration** — `make migrate-create name=add_orders_index`, write both `up` and
`down`. A migration without a working `down` is not reviewable.

**A new external client** — port in `usecase/<domain>/ports.go`, real implementation in
`adapter/<name>`, fake in `adapter/inmem`.

Concrete code for each step: `references/patterns.md`.

## How to change existing code

- **Match the surrounding code before improving it.** A package half-converted to a new
  pattern is worse than one consistently using the old one.
- **Refactor and behavior change go in separate commits.** Otherwise review is guesswork
  and `git bisect` stops helping.
- **Migrate what you're already touching.** Rewriting an untouched package is unpaid risk.
- **Delete on the way past** — unused exports, one-caller interfaces, a wrapper that only
  forwards. In Go an unused abstraction costs more than duplicated code.
- **Behavior change gets a test.** Bug fix gets a regression test naming the bug.
- **Keep `inmem` in step with `postgres`.** Both implement the same port; when the port
  changes, the compiler tells you — listen to it instead of commenting the fake out.

Modernization order for legacy Go and migration recipes: `references/evolution.md`.

## Anti-patterns

| Smell | Instead |
|---|---|
| `interface{}` / `any` in signatures | concrete types, or a small typed interface |
| Interface declared next to its only implementation | declare it in `usecase`, where it's called |
| `pgtype.Text` or `sql.NullString` in the domain | map at the repository boundary |
| Returning `error` strings and comparing text | sentinel errors + `errors.Is` |
| `context.TODO()` in production paths | thread the real context |
| `panic` on a bad request | return a domain error |
| Global `db`, global logger, `init()` wiring | constructor parameters, wired in `main` |
| Goroutine started without a way to stop it | `errgroup` + context, or don't start it |
| `time.Sleep` in tests | `testing/synctest`, or a channel/`Eventually` helper |
| Generated mocks for a 2-method interface | hand-written fake in `adapter/inmem` |
| Business rules inside the handler | usecase; the handler only translates |
| Migration with an empty `down` | write the real rollback |

## References

- `references/architecture.md` — layers, package boundaries, wiring, transactions
- `references/libraries.md` — installs, `sqlc.yaml`, `oapi-codegen.yaml`, `.golangci.yml`
- `references/patterns.md` — handlers, DTO validation, errors, context, concurrency, SQL
- `references/run-modes.md` — the three modes, Docker, Makefile, config, migrations
- `references/testing.md` — table tests, fakes, testcontainers, synctest, CI
- `references/evolution.md` — modernizing legacy Go, migration order, review checklist
- `assets/` — copy-ready Dockerfiles, compose files, Makefile, linter and codegen configs
