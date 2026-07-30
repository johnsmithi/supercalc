# The three run modes

| | Mock | Local | Prod |
|---|---|---|---|
| Command | `make run-mock` | `make dev` | `make prod` |
| `APP_MODE` | `mock` | `local` | `production` |
| Repositories | `adapter/inmem` | `adapter/postgres` | `adapter/postgres` |
| Database | none | Postgres in Compose | Postgres in Compose / managed |
| Migrations | skipped | at startup | at startup |
| Reload | `go run` | `air` in the container | none |
| Docker | no | yes | yes |
| Port | 8080 | 8080 | 8080 |
| Answers | "does the API shape work?" | "do SQL and the contract hold?" | "does the artifact work?" |

Why all three: mock mode keeps work moving when Postgres, a queue, or a third-party
sandbox is unavailable, and it makes handler tests fast and deterministic. Local mode is
the only honest check of SQL and migrations — an in-memory repo happily accepts rows the
real schema rejects (missing NOT NULL, violated unique index, wrong enum). Prod mode
catches what exists only in a real build: a missing env var, CGO accidentally enabled so
the binary won't run in a static image, migrations that fail against an empty database,
a `scratch` image with no CA certificates or timezone data.

## Mode 1 — mock

```bash
make run-mock
```

Not a mocking framework: a second implementation of the same ports, chosen by one switch
in `main`. That's the concrete payoff of declaring ports in `usecase`.

```go
// internal/adapter/inmem/order_repository.go
type OrderRepository struct {
	mu     sync.RWMutex
	orders map[string]domain.Order
}

func (r *OrderRepository) ByID(ctx context.Context, id string) (*domain.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	o, ok := r.orders[id]
	if !ok {
		return nil, fmt.Errorf("order %s: %w", id, domain.ErrNotFound)
	}
	return &o, nil
}
```

The fake must return the same domain errors as the real repository. A fake that returns
`nil, nil` for a missing row produces a service that works in mock mode and panics in
production.

Seed data lives in `adapter/inmem/seed.go` and is deterministic — fixed IDs and
timestamps, so mock mode is demoable and testable.

**Rule: a port change updates both implementations in the same commit.** The compiler
enforces this for signatures; behavior parity is on you.

## Mode 2 — local with real Postgres

```bash
cp .env.docker.example .env.docker
make dev
```

Compose starts Postgres and the service; the service applies migrations at startup and
`air` rebuilds on file change. Source is bind-mounted, the Go build cache is a named
volume so rebuilds stay fast.

```bash
make logs                 # docker compose logs -f api
make psql                 # psql into the running database
make down                 # stop; `make down-v` also drops the volume
make migrate-create name=add_orders_index
```

Migrations are created with the `migrate/migrate` image (no local CLI install, no build
tags) but *applied* by the service binary. One application path means the schema can't
differ between your laptop and production.

When Docker file-watching is slow on macOS, run Postgres alone and the service on the
host — `make db` then `make run`. Same DSN, same behavior.

## Mode 3 — production

```bash
make prod
```

Multi-stage build: `golang:1.25-alpine` compiles a static binary, `distroless/static`
runs it as a non-root user. No shell, no package manager, no source — a few megabytes and
very little to attack.

```dockerfile
RUN CGO_ENABLED=0 GOOS=linux go build \
      -trimpath \
      -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
      -o /out/api ./cmd/api
```

`CGO_ENABLED=0` is what makes the binary run in a static image at all; `-trimpath` keeps
build paths out of it, so builds are reproducible; the `-X` flags put version and commit
into `/healthz` output, which is how you tell what's actually deployed.

Unlike a frontend build, nothing is baked in at compile time — Go reads env at startup, so
one image serves every environment natively. What must be verified here is that the
service *fails loudly* when required config is missing, rather than starting with an empty
DSN and erroring on the first request.

## Config

```go
// internal/infra/config/config.go
type Mode string

const (
	ModeMock       Mode = "mock"
	ModeLocal      Mode = "local"
	ModeProduction Mode = "production"
)

type Config struct {
	AppMode     Mode
	HTTPAddr    string
	DatabaseURL string
	LogLevel    slog.Level
	Version     string
}

func Load() (Config, error) {
	var errs []error

	cfg := Config{
		AppMode:  Mode(get("APP_MODE", "local")),
		HTTPAddr: get("HTTP_ADDR", ":8080"),
		LogLevel: parseLevel(get("LOG_LEVEL", "info")),
	}

	// Required only where it makes sense: mock mode has no database.
	if cfg.AppMode != ModeMock {
		cfg.DatabaseURL = os.Getenv("DATABASE_URL")
		if cfg.DatabaseURL == "" {
			errs = append(errs, errors.New("DATABASE_URL is required unless APP_MODE=mock"))
		}
	}

	switch cfg.AppMode {
	case ModeMock, ModeLocal, ModeProduction:
	default:
		errs = append(errs, fmt.Errorf("APP_MODE %q: must be mock, local or production", cfg.AppMode))
	}

	return cfg, errors.Join(errs...)
}
```

Two deliberate choices. Config is read **once, at startup, in one place** — scattered
`os.Getenv` calls mean a typo surfaces as a runtime nil hours later. And errors are
**accumulated with `errors.Join`** rather than returned on the first failure, so a fresh
deployment reports every missing variable at once instead of one per restart.

`main` exits non-zero on error before opening any port. A service that starts with broken
config and fails on the first request is worse than one that never starts: the orchestrator
marks it healthy.

## Env files

| File | Committed | Purpose |
|---|---|---|
| `.env.example` | yes | template with every supported variable, documented |
| `.env.mock` | yes | `APP_MODE=mock`, no DSN |
| `.env.docker.example` | yes | template for Compose values |
| `.env.docker` | **no** | real DB password, image tags, ports |
| `.env` | **no** | personal local overrides |

Compose is invoked with `--env-file .env.docker` so it never silently picks up a different
`.env`. Nothing that reaches a browser exists here, but the DSN contains a password —
`.env.docker` stays out of git, and production values come from the orchestrator's secret
store, never from a file in the image.

## Makefile

```make
.PHONY: run-mock dev prod build test lint generate

run-mock:            ## mode 1 — no dependencies
	APP_MODE=mock go run ./cmd/api

dev:                 ## mode 2 — Postgres + live reload
	docker compose --env-file .env.docker up --build

prod:                ## mode 3 — the real artifact
	docker compose --env-file .env.docker -f docker-compose.prod.yml up --build

generate:            ## regenerate sqlc + oapi-codegen output
	go tool sqlc generate
	go tool oapi-codegen -config oapi-codegen.yaml api/openapi.yaml

test:
	go test -race -count=1 ./...

test-integration:    ## repository tests against real Postgres via testcontainers
	go test -race -count=1 -tags=integration ./...

lint:
	golangci-lint run

migrate-create:
	docker run --rm -v $(PWD)/migrations:/migrations migrate/migrate \
		create -ext sql -dir /migrations -seq $(name)
```

`-count=1` disables the test cache — a cached pass on changed infrastructure is a lie.

## CI

```yaml
- uses: actions/setup-go@v5
  with: { go-version: '1.25' }
- run: go mod download
- run: make generate && git diff --exit-code   # generated code must be committed and current
- run: golangci-lint run
- run: go test -race -count=1 ./...
- run: go test -race -count=1 -tags=integration ./...
- run: docker build -f docker/Dockerfile -t api:${{ github.sha }} .
```

The `git diff --exit-code` after `make generate` is the check that keeps `sqlc` and
`oapi-codegen` output honest: if someone edited generated code by hand or changed a query
without regenerating, CI fails instead of production.
