# Patterns

## Router

```go
// internal/adapter/http/router.go
func NewRouter(orders *order.Service, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()

	oh := &OrderHandler{svc: orders}
	mux.HandleFunc("GET /api/orders", oh.List)
	mux.HandleFunc("POST /api/orders", oh.Create)
	mux.HandleFunc("GET /api/orders/{id}", oh.Get)
	mux.HandleFunc("POST /api/orders/{id}/cancel", oh.Cancel)

	mux.HandleFunc("GET /healthz", health)   // liveness: process is up
	mux.HandleFunc("GET /readyz", ready(db)) // readiness: dependencies are reachable

	return middleware.Chain(mux,
		middleware.RequestID,
		middleware.Logging(log),
		middleware.Recovery(log),
		middleware.Timeout(30*time.Second),
	)
}
```

Liveness and readiness are separate on purpose: a failing readiness probe should take the
instance out of the load balancer, a failing liveness probe restarts it. One endpoint for
both causes restart loops whenever the database blips.

Middleware is a plain `func(http.Handler) http.Handler` — no framework needed:

```go
func Chain(h http.Handler, mw ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mw) - 1; i >= 0; i-- {
		h = mw[i](h)
	}
	return h
}
```

## Handler

The handler decodes, validates, calls the usecase, and translates. Nothing else.

```go
func (h *OrderHandler) Cancel(w http.ResponseWriter, r *http.Request) {
	o, err := h.svc.Cancel(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toOrderResponse(o))
}

func (h *OrderHandler) Create(w http.ResponseWriter, r *http.Request) {
	req, err := decode[CreateOrderRequest](r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	o, err := h.svc.Create(r.Context(), req.toCommand())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toOrderResponse(o))
}
```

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

## DTO validation

```go
type FieldError struct {
	Field string `json:"field"`
	Msg   string `json:"message"`
}

func (e FieldError) Error() string { return e.Field + ": " + e.Msg }

type CreateOrderRequest struct {
	CustomerID   string `json:"customer_id"`
	TotalKopecks int64  `json:"total_kopecks"`
	Currency     string `json:"currency"`
}

func (r CreateOrderRequest) Validate() error {
	var errs []error
	if r.CustomerID == "" {
		errs = append(errs, FieldError{"customer_id", "required"})
	}
	if r.TotalKopecks <= 0 {
		errs = append(errs, FieldError{"total_kopecks", "must be positive"})
	}
	if r.Currency != "RUB" && r.Currency != "USD" {
		errs = append(errs, FieldError{"currency", "must be RUB or USD"})
	}
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %w", domain.ErrInvalid, errors.Join(errs...))
}
```

Wrapping in `domain.ErrInvalid` lets the error mapper return 400 without knowing what a
`FieldError` is, while `errors.As` can still dig the field list out for the response body.

## Error mapping

One place turns domain errors into HTTP. Handlers never pick status codes.

```go
// internal/adapter/http/errors.go
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	status, title := http.StatusInternalServerError, "internal error"

	switch {
	case errors.Is(err, domain.ErrNotFound):
		status, title = http.StatusNotFound, "not found"
	case errors.Is(err, domain.ErrInvalid):
		status, title = http.StatusBadRequest, "invalid request"
	case errors.Is(err, domain.ErrConflict):
		status, title = http.StatusConflict, "conflict"
	case errors.Is(err, context.DeadlineExceeded):
		status, title = http.StatusGatewayTimeout, "upstream timeout"
	}

	// RFC 9457 problem details
	body := problem{Type: "about:blank", Title: title, Status: status}
	if status < 500 {
		body.Detail = err.Error()             // safe: domain errors carry no internals
		body.Fields = collectFieldErrors(err)
	} else {
		logger.From(r.Context()).Error("request failed", "err", err)
	}

	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
```

The 5xx branch logs and returns nothing specific: internal errors often contain a query,
a host, or a driver message, and none of that belongs in a response.

## Context

- First parameter, always named `ctx`, never stored in a struct.
- Values in context are for request-scoped metadata only — request ID, logger, auth
  subject, transaction handle. Never for dependencies.
- Typed unexported key types (`type ctxKey struct{}`), never a bare string.

```go
// internal/infra/logger/context.go
type ctxKey struct{}

func Into(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, ctxKey{}, l)
}

func From(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(ctxKey{}).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}
```

Middleware puts a logger carrying the request ID into the context, so every log line down
the stack correlates without threading a logger through every signature.

## Concurrency

Every goroutine needs an owner who can stop it and observe its error.

```go
func (s *Service) EnrichAll(ctx context.Context, ids []string) ([]domain.Order, error) {
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(8)                              // bound the fan-out

	out := make([]domain.Order, len(ids))
	for i, id := range ids {
		g.Go(func() error {
			o, err := s.repo.ByID(ctx, id)
			if err != nil {
				return fmt.Errorf("enrich %s: %w", id, err)
			}
			out[i] = *o                        // distinct index: no mutex needed
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	return out, nil
}
```

`SetLimit` matters — unbounded fan-out over a request-sized slice is how a service
exhausts its database connection pool under load.

Rules: no `go` without a plan for cancellation; no goroutine writing to a shared map
without a mutex; channels for streaming, `errgroup` for fan-out; `sync.WaitGroup` only
when there are no errors to collect.

## SQL and sqlc

```sql
-- db/query/order.sql
-- name: GetOrder :one
SELECT * FROM orders WHERE id = $1;

-- name: ListOrders :many
SELECT * FROM orders
WHERE (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: UpdateOrderStatus :exec
UPDATE orders SET status = $2, updated_at = now() WHERE id = $1;
```

`sqlc.narg` gives a genuinely nullable filter, which is how you avoid building SQL by
string concatenation for optional filters — the pattern that produces injection bugs.

Rules: explicit column lists in production queries (`SELECT *` is fine only when sqlc
regenerates on schema change, which it does here); always `LIMIT` a list endpoint; index
anything in `WHERE` or `ORDER BY`; money as `int64` minor units, never `float`.

## Migrations

```
migrations/000001_create_orders.up.sql
migrations/000001_create_orders.down.sql
```

Applied from the binary at startup, so the running code and the schema can't disagree.

`//go:embed` cannot reference paths outside its own package directory — no `..` — so the
embed declaration lives in the `migrations/` directory itself and is imported from there:

```go
// migrations/embed.go
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
```

```go
// internal/infra/migrate/migrate.go
func Up(dsn string) error {
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("migrations source: %w", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, dsn)
	if err != nil {
		return fmt.Errorf("migrate init: %w", err)
	}
	defer m.Close()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("migrate up: %w", err)
	}
	return nil
}
```

`ErrNoChange` is the normal case on restart and must not be treated as failure.

Writing them: every `up` gets a real `down`; expand-then-contract for anything
destructive (add column → backfill → switch reads → drop old column, across releases);
`CREATE INDEX CONCURRENTLY` on large tables — but note it can't run inside a transaction,
so that migration needs its own file.

## Graceful shutdown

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

The shutdown context is deliberately `context.Background()`, not `gctx` — `gctx` is
already cancelled at that point, and draining in-flight requests needs a live context.
