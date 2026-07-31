# SuperCalc

A calculator, built as a monorepo: a React 19 frontend and a Go HTTP service, with
Postgres, an nginx edge proxy, and a full telemetry stack.

The frontend never does arithmetic. Every calculation is a request to the service, which is
the whole point — it makes the system a real end-to-end slice rather than a widget.

---

## 1. Prerequisites

| | |
|---|---|
| Node.js | 22+ |
| Go | 1.26+ |
| Docker Desktop | only for the `dev` and `prod` states |

Nothing else to install: linters, code generators and the live-reloader come from
`go.mod` and `package.json`.

## 2. First run

```bash
make init
```

This is always the first command. It creates the three gitignored env files from their
`.example` templates and reports which already existed — it never overwrites, because one
of them holds your database password.

| It creates | Read by |
|---|---|
| `.env.docker` | Docker Compose — ports, DB password, image tags, replica count |
| `apps/api/.env` | the service when run on the host — personal overrides |
| `apps/web/.env.local` | Vite, in every mode, on top of the committed `.env.<mode>` files |

Then install dependencies:

```bash
npm --prefix apps/web ci
```

```bash
cd apps/api && go mod download
```

## 3. Run it

```bash
make
```

Run with no arguments and it prints the matrix below. Every way of running the system is
`make <category> <state>`:

| | **frontend** | **backend** | **all** |
|---|---|---|---|
| **local** | Vite + MSW, no Docker | `go run`, in-memory repositories | both, on the host |
| **dev** | web container + its deps | api container + Postgres | everything in Docker |
| **prod** | build the web image | build the api image | full stack behind nginx |

Word order does not matter — `make dev all` is the same as `make all dev`. Leave the
category out and it means `all`. Leaving the state out is an error: there is no sensible
default between "on my laptop" and "in Docker".

**If you only want to see it work, this is the line:**

```bash
make all dev
```

Postgres, the service (with live reload and migrations applied at startup), the Vite dev
server, and the whole telemetry stack. Then open:

- app → http://localhost:5173
- API → http://localhost:8080
- dashboards → http://localhost:3000

---

## 4. Which state, and when

### `local` — nothing but your laptop

```bash
make all local
```

Neither side needs the other, a database, or a network. The frontend answers itself from
MSW handlers; the service uses in-memory repositories. This is the fast inner loop: UI work,
a feature whose API isn't written yet, working offline, predictable demos.

One consequence worth knowing: **the frontend never evaluates an expression**, so its mocks
cannot compute either. They serve *recorded* responses from
`apps/web/src/mocks/fixtures/calculations.ts`. An expression that isn't in that transcript
comes back as `501 not recorded`, naming the file to add it to. That is deliberate — a
second parser in TypeScript would drift from the Go one silently, and a mock that answers
confidently but differently is worse than one that admits it does not know.

So for free-form typing, use `dev`.

### `dev` — everything real, in Docker

```bash
make all dev
```

The only state where the API contract and the SQL are actually exercised. Vite proxies
`/api` to the service inside the Compose network, so the browser stays on one origin and
CORS never comes up.

```bash
make logs-api      # follow the service log
make psql          # a psql shell in the running database
make down          # stop; make down-v also drops the database volume
```

If Docker file-watching is slow (common on macOS), run the containers you need and the app
you're editing on the host — same URLs, same proxy:

```bash
make db && cd apps/api && make run-dev
```

### `prod` — the artifacts that would ship

```bash
make all prod
```

Everything behind the edge proxy at http://localhost:8080.

```
browser → edge (nginx)
            ├── /      → web   (static bundle, nginx)
            └── /api/  → api   (Go, N replicas, least_conn balanced)
                           └──→ db (postgres, internal only)
```

**Only the edge publishes a port** — web, api and db are reachable on the Compose network
only, the same shape as a deployment behind an ingress. The images are the real ones: a
static bundle with no Node in it, a static binary in distroless with no shell.

This state catches the class of bugs that exist only in a built artifact — env vars inlined
at build time, a missing SPA fallback so deep links 404, a base image whose Go is older than
`go.mod` requires, migrations against an empty database.

Scale the API and let the edge notice:

```bash
make scale n=4
```

nginx resolves the `api` hostname once at startup, so `scale` restarts the edge after
scaling. Every replica runs migrations on boot, which is safe: golang-migrate takes a
Postgres advisory lock, so they serialize and only one migrates.

Neither app image bakes configuration in at build time — the web entrypoint renders
`/config.js` from container env, and Go reads env directly. The same images are promoted
from staging to production unchanged:

```bash
API_URL=https://api.staging.example.com make all prod
```

---

## 5. Using the calculator

Click the keys or type on a real keyboard: digits, `+ - * /`, `(` `)`, `^`, `%`,
`r` for √, `Enter` for `=`, `Backspace`, `Escape` to clear.

Three operations behave in ways calculators disagree about, so they are pinned down
explicitly — the rules live in `apps/api/internal/domain/expression.go`:

| | | |
|---|---|---|
| `^` | `2^3^2` = 512, `-2^2` = −4 | right-associative, binds tighter than `* /`, looser than the unary sign |
| `√` | press it and it computes immediately | applies to everything entered so far, no `=` needed: `2+3` then √ is `√(2+3)` |
| `%` | `550-90%` = 55, `400*25%` = 100 | percent **of the left operand** for `+` and `−`; plain ÷100 for `*`, `/` and on its own |

Every press of `=` or √ is a round trip to the service, stored against a session id. That id
is generated by whichever side sees the request first — the browser from `localStorage`, or
the server when the header is absent — and then kept by both. It groups your history; it is
not authentication.

---

## 6. Everyday commands

| | |
|---|---|
| `make init` | create the gitignored env files (safe to re-run) |
| `make all dev` | the whole system in Docker |
| `make all local` | both apps on the host, no Docker |
| `make test` | both test suites |
| `make lint` | both linters |
| `make obs` | open Grafana |
| `make logs-api` / `logs-web` / `logs-edge` / `logs-otel` | follow one container |
| `make db` | Postgres alone, for host runs |
| `make psql` | psql in the running database |
| `make scale n=<N>` | rescale API replicas (prod) |
| `make down` / `down-v` | stop; `-v` also drops the database |
| `make clean` | remove build output |

Per-app targets live in `apps/api/Makefile` (`run-local`, `run-dev`, `build`, `test`,
`migrate-create`) and `apps/web/package.json`. The root Makefile owns anything spanning
containers.

---

## 7. Looking at what it's doing

The telemetry stack runs in **both** `dev` and `prod` — always on, so the pipeline is
exercised daily rather than first tested during an incident. It costs roughly 1.5–2 GB of
RAM.

```bash
make obs
```

Grafana opens straight onto **SuperCalc — overview**: health tiles, traffic and errors by
route, latency, domain events, database pool, Go runtime, and the service's logs.
**SuperCalc API — RED** goes deeper per route.

The path from a bad graph to the cause is a chain of clicks: **latency spike → exemplar
diamond → the trace that caused it → that request's log lines**, filtered by `trace_id`. If
any step needs copying an id by hand, the datasource provisioning is wrong.

| | |
|---|---|
| Grafana | http://localhost:3000 |
| Prometheus | http://localhost:9090 |
| Tempo | http://localhost:3200 |
| Loki | http://localhost:3100 |

Everything binds to `127.0.0.1` and nothing is authenticated — Grafana runs with anonymous
admin, which is fine locally and nowhere else. Dashboards are provisioned from
`infra/observability/grafana/dashboards/*.json`, so a change is a reviewable diff; edits made
in the UI vanish with `make down-v`.

---

## 8. Layout

```
apps/
  web/                    React 19 + TypeScript + Vite
    src/app/              providers, router, layout
    src/features/calc/    the calculator: keypad, display, API hooks
    src/shared/           http client, session id, runtime config
    src/mocks/            MSW handlers and recorded responses
    docker/               Dockerfile, Dockerfile.dev, nginx, entrypoint
  api/                    Go HTTP service
    cmd/api/              wiring and graceful shutdown
    internal/domain/      the expression parser and its rules
    internal/usecase/     application logic and its ports
    internal/adapter/     http / postgres / inmem
    internal/infra/       config, logging, telemetry, pool, migrations
    migrations/           golang-migrate, embedded and applied at startup
infra/
  nginx/                  edge reverse proxy and load balancer (prod)
  observability/          OTel Collector, Prometheus, Tempo, Loki, Grafana
docker-compose.yml        dev
docker-compose.prod.yml   prod
Makefile                  make <frontend|backend|all> <local|dev|prod>
```

Each app owns its own `docker/` and `.env*`; the root owns everything spanning both.

### Environment files

| File | In git | Purpose |
|---|---|---|
| `.env.docker` | **no** | Compose wiring: ports, DB password, image tags, replicas, rate limits |
| `.env.docker.example` | yes | template for the above |
| `apps/web/.env` | yes | frontend defaults shared by every mode |
| `apps/web/.env.mock` `.env.development` `.env.production` | yes | per-mode frontend settings |
| `apps/web/.env.local.example` | yes | template for personal frontend overrides |
| `apps/web/.env.local` | **no** | personal frontend overrides, loaded by Vite in every mode |
| `apps/api/.env.example` | yes | every variable the service understands |
| `apps/api/.env` | **no** | personal service overrides for host runs |

The two apps deliberately disagree about `.env`: Vite layers `.env.<mode>` on top of a
committed `.env`, while the service reads the environment directly and keeps its committed
template in `.env.example`. `.gitignore` encodes exactly this.

The service never reads a file — it reads the environment, so configuration behaves the same
inside and outside Docker. `apps/api/.env` reaches it because `apps/api/Makefile` includes
and exports it for the `run-*` targets; in Docker, Compose does the same job explicitly.

⚠️ Only `VITE_`-prefixed variables reach the browser, and they reach it in cleartext.
Never put a secret there.

---

## 9. Tests and linting

```bash
make test
```

```bash
make lint
```

Service: `go test -race`, table-driven, with repository tests tagged `integration` running
against a real Postgres via testcontainers. Frontend: Vitest and Testing Library, Playwright
for E2E.

`golangci-lint` is not vendored — install it separately for `make lint` on the Go side.

---

## 10. Not built yet

Stated so nobody goes looking:

- **No OpenAPI spec.** [BACKEND-GOLANG.md](BACKEND-GOLANG.md) describes contract-first as the
  target; with two endpoints it would be ceremony. The generator config comes back with the
  spec.
- **No sqlc.** Three queries are written with pgx directly; a generator earns its place when
  column/struct drift becomes a real risk.
- **No auth.** The session id groups history and nothing more.
- **No frontend tests yet.** The suite is wired, the cases are not written.

---

## 11. Troubleshooting

| Symptom | Cause |
|---|---|
| `make all dev` fails immediately | `.env.docker` was not created — run `make init` |
| `Ports are not available: … bind: address already in use` | something on the host holds the port. Usually a leftover from `make backend local`: `go run` compiles to a cache directory, so the process shows up as plain `api` and survives killing the `go run` parent. Find it with `lsof -nP -iTCP:8080 -sTCP:LISTEN`, or clear them all with `pkill -f 'go-build.*/api'` |
| `go mod download` fails with `go.mod requires go >= X` | the `golang:` base image in `apps/api/docker/Dockerfile*` is older than the `go` directive in `go.mod`. A `tool` dependency can raise that directive — `air` is why the floor is 1.26 |
| Port 5173 is open but nothing loads | `server.host: true` missing in `vite.config.ts` — Vite listens on `127.0.0.1` inside the container |
| `api` never becomes healthy | it isn't answering `/healthz`, or migrations failed — `make logs-api` |
| Everything breaks after `npm i` on the host | rebuild: `docker compose --env-file .env.docker build --no-cache web` |
| `/orders/42` 404s on reload in prod | `try_files ... /index.html` missing from the nginx config |
| Users see a stale version after deploy | `index.html` got cached — it must be served `no-cache` |
| `501 not recorded` in local mode | the expression isn't in `apps/web/src/mocks/fixtures/calculations.ts` — add it, or use `make all dev` |
| No traces in Tempo | `OTEL_EXPORTER_OTLP_ENDPOINT` unset, collector down (`make logs-otel`), sample ratio 0, or the process exited without flushing |
| Exemplar diamonds never appear | needs all three: measurement recorded inside a sampled span, collector `enable_open_metrics`, Prometheus `--enable-feature=exemplar-storage` |
| Log lines have no `trace_id` | the call used `Info` instead of `InfoContext`, so the handler never saw a context |
| Prometheus memory climbing | cardinality leak — an id ended up as a metric label; find it with `topk(10, count by (__name__)({__name__=~".+"}))` |
| Tempo or Loki crash-loops on first start | volume permissions; both run as `user: "0"` locally for this reason |
| `edge` exits at startup | `nginx -t` failed — the reason is the first line of `make logs-edge` |
| Traffic still hits only the old replicas after scaling | the edge resolved `api` at startup; use `make scale n=<N>` |

---

## 12. How we build things here

The conventions this repo follows, and the reasoning behind them:

- [FRONTEND-REACTJS.md](FRONTEND-REACTJS.md) — React architecture, state, data, run modes
- [BACKEND-GOLANG.md](BACKEND-GOLANG.md) — Go layering, errors, ports, SQL, migrations
- [OBSERVABILITY.md](OBSERVABILITY.md) — instrumentation, metrics, tracing, alerting

They are also installed as skills in `.claude/skills/`, so they apply automatically when
working in this repository with Claude Code.
