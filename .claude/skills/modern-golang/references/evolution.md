# Evolving an existing Go service

Most work is changing code someone else wrote. The goal is steady improvement without ever
leaving the service half-migrated — a state worse than either endpoint.

## Modernization order

Each step makes the next safer and cheaper.

1. **Tooling.** `golangci-lint`, `go vet`, `-race` in CI, pin the Go version in `go.mod`.
   No product risk, and it reveals how big the problem actually is.
2. **The three run modes.** Config in one place, `APP_MODE`, Docker, Makefile. Do this
   early — it's what makes everything after it verifiable.
3. **Context and errors.** Thread `ctx` end to end; replace `errors.New(fmt.Sprintf(...))`
   with `%w` wrapping; introduce sentinel errors on boundaries. This unlocks timeouts,
   cancellation and honest error mapping all at once.
4. **Logging.** `logrus`/`zap` → `log/slog`, with the request logger in context.
5. **Routing.** Third-party router → stdlib `net/http` if the router is only doing method
   and path matching. If it's carrying real middleware infrastructure, leave it.
6. **Data access.** Hand-written `database/sql` scanning or an ORM → `sqlc` + `pgx`, one
   query set at a time. Usually the largest single win in both bugs and line count.
7. **Layering.** Extract `domain` first (it has no dependencies, so it moves cleanly),
   then ports, then adapters. Do file moves as their own commit.
8. **Contract.** Introduce `api/openapi.yaml` and `oapi-codegen` once handlers are stable.

## Migration recipes

### `database/sql` scanning → sqlc

```go
// before
rows, err := db.QueryContext(ctx, "SELECT id, number, status FROM orders WHERE status=$1", s)
if err != nil { return nil, err }
defer rows.Close()
var out []Order
for rows.Next() {
    var o Order
    if err := rows.Scan(&o.ID, &o.Number, &o.Status); err != nil { return nil, err }
    out = append(out, o)
}
return out, rows.Err()          // ← the line everyone forgets
```

```go
// after: SQL in db/query/order.sql, this is the whole Go side
rows, err := q.ListOrdersByStatus(ctx, status)
```

Column order mismatches and the missing `rows.Err()` check — the two most common
`database/sql` bugs — stop being possible.

### ORM → sqlc

Migrate query by query, keeping both paths alive behind the repository interface until the
last caller moves. Start with the queries that show up in slow-query logs: those are
usually the ones the ORM was generating badly, so you get a performance win to justify the
work.

### Global `db` / global logger → constructor injection

```go
// before
var db *sql.DB
func init() { db, _ = sql.Open(...) }

// after
type OrderRepository struct{ pool *pgxpool.Pool }
func NewOrderRepository(pool *pgxpool.Pool) *OrderRepository { ... }
```

Globals are why the service can't be tested without a database and can't run in mock mode.
This refactor is mechanical and unblocks everything else.

### Fat handler → usecase

Move business rules out in three steps, each independently reviewable: extract the logic
into an unexported function in the same package; move that function to
`usecase/<domain>`; introduce the port and swap the direct DB call for it.

### `interface{}` → concrete types

Usually a symptom, not a cause. Look for the generic helper it feeds; often it can become
a real generic function now, or disappear entirely because the call sites want three
different things.

## Rules for changing code

- **Consistency beats local correctness.** Finish the package or don't start it.
- **One concern per commit.** File moves, renames and behavior changes stay separate, or
  review becomes guesswork and `git bisect` stops helping.
- **Migrate what you're already touching.** Rewriting an untouched package is unpaid risk.
- **Delete on the way past.** Unused exports, one-caller interfaces, wrappers that only
  forward. In Go an unnecessary abstraction costs more than duplicated code — the language
  is built for the latter.
- **Behavior change gets a test**, named after the bug.
- **Keep `inmem` in step with `postgres`.** The compiler catches signature drift; behavior
  parity is on you.
- **Never edit generated code.** Change the query or the spec and regenerate; CI checks it.

## Review checklist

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
