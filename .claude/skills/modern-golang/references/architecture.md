# Architecture

## Full layout

```
cmd/
  api/main.go
internal/
  domain/
    order.go                 entity + behavior
    errors.go                ErrNotFound, ErrConflict, ErrInvalid
  usecase/
    order/
      service.go             application logic
      ports.go               Repository, PaymentGateway, TxManager
  adapter/
    http/
      router.go              ServeMux wiring
      order_handler.go
      dto.go                 request/response types + Validate()
      errors.go              domain error → HTTP status (RFC 9457 problem+json)
      middleware/
        logging.go recovery.go requestid.go timeout.go
      api/
        gen.go               oapi-codegen output — never edited by hand
    postgres/
      sqlcgen/               sqlc output — never edited by hand
      order_repository.go    implements usecase/order.Repository
      tx.go                  TxManager implementation
    inmem/
      order_repository.go    same ports, in-memory — powers mock mode
      seed.go
  infra/
    config/config.go
    logger/logger.go
    postgres/pool.go
    migrate/migrate.go       //go:embed migrations + golang-migrate iofs
api/
  openapi.yaml               hand-written contract, source of truth
db/
  query/order.sql            SQL for sqlc
migrations/
  000001_init.up.sql
  000001_init.down.sql
Makefile  sqlc.yaml  oapi-codegen.yaml  .golangci.yml
```

## Layers and what may import what

| Package | May import | Must not import |
|---|---|---|
| `domain` | stdlib only | anything else in the project |
| `usecase` | `domain` | `adapter`, `infra`, any driver |
| `adapter/*` | `usecase`, `domain`, `infra` | other adapters |
| `infra` | stdlib + drivers | `usecase`, `adapter`, `domain` |
| `cmd/api` | everything | — |

`internal/` is not decoration: it makes these packages unimportable from outside the
module, so the boundary is enforced by the toolchain rather than by review.

Adapters not importing each other is the rule people break first — an HTTP handler
reaching into `adapter/postgres` for "just one query" collapses the whole structure.

## The domain layer

Entities with behavior, and sentinel errors. No tags, no framework types.

```go
// internal/domain/order.go
package domain

type Status string

const (
	StatusPending   Status = "pending"
	StatusPaid      Status = "paid"
	StatusCancelled Status = "cancelled"
)

type Order struct {
	ID         string
	Number     string
	CustomerID string
	Status     Status
	TotalKopecks int64
	CreatedAt  time.Time
}

// Cancel encodes a business rule, so it lives on the entity rather than in the
// usecase — every caller gets the same rule for free.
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

```go
// internal/domain/errors.go
package domain

import "errors"

var (
	ErrNotFound         = errors.New("not found")
	ErrConflict         = errors.New("conflict")
	ErrInvalid          = errors.New("invalid")
	ErrAlreadyCancelled = fmt.Errorf("order already cancelled: %w", ErrConflict)
	ErrCannotCancelPaid = fmt.Errorf("cannot cancel a paid order: %w", ErrConflict)
)
```

Wrapping specific errors around a general one means `adapter/http` can map on the general
category (`errors.Is(err, domain.ErrConflict)` → 409) while logs keep the specific cause.
New domain errors then need no change to the HTTP mapping.

## Ports live in usecase

```go
// internal/usecase/order/ports.go
package order

type Repository interface {
	ByID(ctx context.Context, id string) (*domain.Order, error)
	List(ctx context.Context, f Filter) ([]domain.Order, error)
	Save(ctx context.Context, o *domain.Order) error
}

type TxManager interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}
```

Declared where they're consumed. This is dependency inversion and ordinary Go idiom at
the same time, so it costs nothing — and it means `usecase` compiles with no knowledge
that Postgres exists.

## The usecase layer

```go
// internal/usecase/order/service.go
type Service struct {
	repo Repository
	tx   TxManager
	log  *slog.Logger
}

func NewService(repo Repository, tx TxManager, log *slog.Logger) *Service {
	return &Service{repo: repo, tx: tx, log: log}
}

func (s *Service) Cancel(ctx context.Context, id string) (*domain.Order, error) {
	var out *domain.Order
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		o, err := s.repo.ByID(ctx, id)
		if err != nil {
			return err                      // already wrapped by the repository
		}
		if err := o.Cancel(); err != nil {  // the rule lives on the entity
			return err
		}
		if err := s.repo.Save(ctx, o); err != nil {
			return err
		}
		out = o
		return nil
	})
	return out, err
}
```

The usecase orchestrates: transaction boundary, sequencing, cross-entity rules. Rules
about a single entity belong on the entity.

## Transactions without leaking pgx

The transaction boundary belongs to the usecase, but `usecase` must not see `pgx.Tx`. The
implementation carries the transaction in the context; repositories pick it up if present:

```go
// internal/adapter/postgres/tx.go
type ctxKey struct{}

type TxManager struct{ pool *pgxpool.Pool }

func (m *TxManager) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx) // no-op after a successful commit

	if err := fn(context.WithValue(ctx, ctxKey{}, tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// querier returns the transaction if one is active, otherwise the pool.
func querier(ctx context.Context, pool *pgxpool.Pool) sqlcgen.DBTX {
	if tx, ok := ctx.Value(ctxKey{}).(pgx.Tx); ok {
		return tx
	}
	return pool
}
```

`inmem.TxManager.WithinTx` just calls `fn(ctx)` — mock mode has no transactions, and
nothing above notices.

## The repository: where mapping happens

```go
// internal/adapter/postgres/order_repository.go
func (r *OrderRepository) ByID(ctx context.Context, id string) (*domain.Order, error) {
	row, err := sqlcgen.New(querier(ctx, r.pool)).GetOrder(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("order %s: %w", id, domain.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("get order %s: %w", id, err)
	}
	return toDomain(row), nil
}

func toDomain(r sqlcgen.Order) *domain.Order {
	return &domain.Order{
		ID:           r.ID,
		Number:       r.Number,
		CustomerID:   r.CustomerID,
		Status:       domain.Status(r.Status),
		TotalKopecks: r.TotalKopecks,
		CreatedAt:    r.CreatedAt.Time,
	}
}
```

Translating `pgx.ErrNoRows` into `domain.ErrNotFound` here is what lets every layer above
stay driver-agnostic. Doing it in the usecase would mean importing pgx there — the exact
leak the layering exists to prevent.

## Wiring in main

```go
func main() {
	if err := run(); err != nil {              // run() returns error so defers execute
		slog.Error("startup failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := logger.New(cfg.LogLevel)

	var (
		orders order.Repository
		txm    order.TxManager
	)

	switch cfg.AppMode {
	case config.ModeMock:
		log.Warn("running with in-memory repositories; no database")
		orders, txm = inmem.NewOrderRepository(inmem.SeedOrders()), inmem.TxManager{}
	default:
		pool, err := infrapg.NewPool(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		if err := migrate.Up(cfg.DatabaseURL); err != nil {
			return err
		}
		orders, txm = postgres.NewOrderRepository(pool), postgres.NewTxManager(pool)
	}

	svc := order.NewService(orders, txm, log)
	srv := &http.Server{Addr: cfg.HTTPAddr, Handler: httpadapter.NewRouter(svc, log)}
	// ... graceful shutdown, see references/run-modes.md
}
```

`main` is the only place with a `switch` on run mode. If that switch appears anywhere
else, a layer has learned something it shouldn't know.

## When a layer is not worth it

Layering is a cost paid for isolation. Don't pay it where there's nothing to isolate:

- A read-only endpoint returning exactly what a query produces doesn't need entity
  behavior — but keep the port, so mock mode still works.
- A single-implementation port with no fake and no test double is just indirection.
- One package per entity beats one package per layer-per-entity. `usecase/order` holds
  the service and its ports; there's no reason for `usecase/order/service` and
  `usecase/order/ports` to be separate packages.
