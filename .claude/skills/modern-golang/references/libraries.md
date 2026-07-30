# Libraries and setup

## Bootstrap

```bash
go mod init github.com/<org>/<service>
go get github.com/jackc/pgx/v5
go get github.com/golang-migrate/migrate/v4
go get github.com/google/go-cmp/cmp
go get github.com/testcontainers/testcontainers-go/modules/postgres
```

Tools go through the `go tool` directive (Go 1.24+), which replaces the old `tools.go`
file with a blank-import list. Tool versions then live in `go.mod` and update with
`go get -u`, so everyone on the team runs the same generator:

```bash
go get -tool github.com/sqlc-dev/sqlc/cmd/sqlc
go get -tool github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen
go get -tool github.com/air-verse/air
```

```bash
go tool sqlc generate
```

`golangci-lint` stays outside `go tool` — it's a large dependency tree that would drag
into the module graph. Install it in CI and locally from its release binary.

## What comes from stdlib

Reaching for a library here is a downgrade:

- **Routing** — `net/http`. Since Go 1.22 `ServeMux` understands methods and wildcards:
  `mux.HandleFunc("GET /orders/{id}", h)`, then `r.PathValue("id")`. Third-party routers
  now buy mostly middleware sugar, at the cost of ecosystem compatibility.
- **Logging** — `log/slog`. Structured, leveled, with `slog.Handler` for JSON in prod and
  text in dev.
- **Errors** — `errors.Is/As/Join`, `fmt.Errorf` with `%w`.
- **Concurrency** — `context`, `sync`, plus `golang.org/x/sync/errgroup` (semi-stdlib).
- **Collections** — `slices`, `maps`.
- **Iteration** — range-over-func and `iter` when a real iterator is warranted; a slice is
  usually better.
- **HTTP client** — `http.Client` with an explicit `Timeout`. Never `http.DefaultClient`
  in service code: it has no timeout, so one slow dependency hangs your goroutines.

## External dependencies

| Package | Why |
|---|---|
| `jackc/pgx/v5` | The Postgres driver. Use `pgxpool`; the native interface beats `database/sql` on both features and speed |
| `sqlc-dev/sqlc` | You write SQL, it generates typed Go. Schema drift becomes a compile error |
| `golang-migrate/migrate/v4` | Migrations as plain SQL, embeddable via `iofs` |
| `oapi-codegen/oapi-codegen/v2` | OpenAPI spec → types + server interface. Spec-first, so the contract can't silently drift |
| `google/go-cmp` | Struct diffs in tests, with readable output |
| `testcontainers/testcontainers-go` | A real Postgres for repository tests |
| `golang.org/x/sync/errgroup` | Goroutine groups with cancellation |
| `air-verse/air` | Live reload in the local Docker mode |

Deliberately not used: an ORM (queries become invisible), a DI framework (`main` is the
wiring), a validation library with struct tags (see below), testify assertions in new code
(stdlib `testing` + `go-cmp` reads better and fails more clearly).

## Why manual validation

DTO validation is a plain method, not struct tags:

```go
func (r CreateOrderRequest) Validate() error {
	var errs []error
	if r.CustomerID == "" {
		errs = append(errs, FieldError{Field: "customer_id", Msg: "required"})
	}
	if r.TotalKopecks <= 0 {
		errs = append(errs, FieldError{Field: "total", Msg: "must be positive"})
	}
	return errors.Join(errs...)
}
```

Tag-based validators move rules into strings the compiler can't check, need reflection at
runtime, and stop at "this field is non-empty" — cross-field and conditional rules end up
in Go anyway, so you maintain two systems. A method is greppable, testable, debuggable,
and `errors.Join` reports every problem at once instead of only the first.

## Config files

### `sqlc.yaml`

```yaml
version: "2"
sql:
  - engine: postgresql
    schema: migrations          # sqlc reads golang-migrate files and ignores the .down ones
    queries: db/query
    gen:
      go:
        package: sqlcgen
        out: internal/adapter/postgres/sqlcgen
        sql_package: pgx/v5
        emit_pointers_for_null_types: true
        emit_empty_slices: true
```

Pointing `schema` at `migrations/` rather than a separate `schema.sql` keeps one source of
truth: a migration that doesn't match the queries fails `make generate`, not production.

### `oapi-codegen.yaml`

```yaml
package: api
output: internal/adapter/http/api/gen.go
generate:
  models: true
  std-http-server: true      # requires oapi-codegen v2.4+
  strict-server: true
  embedded-spec: true
output-options:
  skip-prune: true
```

`strict-server` generates an interface taking typed request structs and returning typed
responses, so a handler that forgets a response shape doesn't compile. `embedded-spec`
lets the service serve its own `/openapi.yaml`.

### `.golangci.yml`

```yaml
version: "2"
linters:
  enable:
    - errcheck        # unchecked errors
    - govet
    - staticcheck
    - revive
    - bodyclose       # leaked HTTP response bodies
    - contextcheck    # dropped context
    - errorlint       # == instead of errors.Is, %v instead of %w
    - noctx           # HTTP requests without context
    - sqlclosecheck
    - rowserrcheck
    - nilerr
    - gosec
  exclusions:
    rules:
      - path: _test\.go
        linters: [gosec, errcheck]
issues:
  max-issues-per-linter: 0
  max-same-issues: 0
```

`errorlint`, `contextcheck` and `noctx` are the ones that catch real bugs rather than
style: a `%v`-formatted error breaks `errors.Is` for every caller, and a dropped context
means a request that can't be cancelled.

### `go.mod` minimum

```
go 1.25
```

Pinning the language version matters: `net/http` routing patterns need 1.22, `go tool`
needs 1.24, `testing/synctest` needs 1.25.

## Adding as you grow

| Need | Package |
|---|---|
| Tracing/metrics | `go.opentelemetry.io/otel` + `prometheus/client_golang` |
| Rate limiting | `golang.org/x/time/rate` |
| Retries with backoff | write it — ~20 lines with `context` |
| JWT | `golang-jwt/jwt/v5` |
| UUIDs | `google/uuid` |
| Decimal money | `shopspring/decimal`, or store kopecks as `int64` (preferred) |
| Message queue | `segmentio/kafka-go`, `nats-io/nats.go` |
| CLI | stdlib `flag`, `spf13/cobra` only for multi-command tools |
