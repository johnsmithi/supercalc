# SuperCalc

A calculator, built as a monorepo: a React 19 frontend and a Go HTTP service, with
Postgres, an nginx edge proxy, and a full telemetry stack.

The frontend never does arithmetic. Every calculation is a request to the service, which is
the whole point — it makes the system a real end-to-end slice rather than a widget.

---

## 1. Architecture

A browser sends an expression, a Go service parses and evaluates it, Postgres remembers it,
and an nginx edge spreads the traffic across API replicas. Nothing is computed in the
browser — that is the design, not an omission, and it is what makes this a system rather
than a widget.

```mermaid
flowchart LR
  browser["Browser<br/>React 19 · TypeScript"]

  subgraph stack["Docker network — only the edge publishes a port"]
    direction LR
    edge["nginx edge<br/>reverse proxy · least_conn<br/>rate limit · request id"]
    web["web<br/>static bundle<br/>behind nginx"]
    api1["api · replica 1<br/>Go"]
    api2["api · replica 2<br/>Go"]
    db[("Postgres<br/>sessions<br/>calculations")]
  end

  subgraph obs["Telemetry — always on"]
    direction LR
    otel["OTel Collector"]
    store["Prometheus · Tempo · Loki"]
    graf["Grafana"]
  end

  browser -->|"/"| edge
  browser -->|"/api/*"| edge
  edge --> web
  edge -->|balances| api1
  edge -->|balances| api2
  api1 --> db
  api2 --> db
  api1 -. OTLP .-> otel
  api2 -. OTLP .-> otel
  otel --> store --> graf
```

| Piece | What it does | Why it is there |
|---|---|---|
| **web** | serves the built bundle | no Node in the image — static files and nothing else |
| **edge** | routes `/` and `/api/*`, balances replicas, rate limits, stamps `X-Request-ID` | cross-cutting concerns in exactly one place, and the only component with a published port |
| **api** | parses, evaluates, persists | the single implementation of the arithmetic |
| **db** | sessions and their calculations | history has to survive a reload |
| **telemetry** | traces, metrics, logs, correlated | so a bad graph leads to the request that caused it |

### What happens when you press `=`

```mermaid
sequenceDiagram
    autonumber
    participant B as Browser
    participant E as nginx edge
    participant A as api replica
    participant D as Postgres

    B->>E: POST /api/calc {"expression": "550-90%"}<br/>X-Session-ID
    E->>A: least_conn picks the freer replica
    A->>A: parse and evaluate — domain layer
    A->>D: upsert session, insert calculation
    D-->>A: created_at
    A-->>E: 201 {"result": 55}<br/>X-Served-By: replica id
    E-->>B: 201
```

The session id travels on every request. Whichever side sees a request first creates it —
the browser from `localStorage`, or the server when the header is absent — and both keep it
afterwards. It groups history; it is not authentication.

### Inside the service

One-way dependencies, so the arithmetic never learns that HTTP or Postgres exist:

```mermaid
flowchart RL
  http["adapter/http<br/>DTO ↔ domain<br/>error → status code"] --> uc
  pg["adapter/postgres<br/>SQL, row ↔ domain"] --> uc
  mem["adapter/inmem<br/>the same ports, in memory"] --> uc
  uc["usecase/calc<br/>orchestration, ports"] --> dom["domain<br/>parser, entities, errors"]
```

`adapter/inmem` is the reason the `local` state needs nothing: it implements the same ports
as Postgres, and `main` picks between them with one `switch`. That is also what makes the
service's tests fast — they run against the real router over in-memory repositories.

---

## 2. Prerequisites

| | |
|---|---|
| Node.js | 22+ |
| Go | 1.26+ |
| Docker Desktop | only for the `dev` and `prod` states |

Nothing else to install: linters, code generators and the live-reloader come from
`go.mod` and `package.json`.

## 3. First run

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

## 4. Run it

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
server, and the whole telemetry stack.

**Where the app lives depends on the state** — the addresses are not the same, because the
topologies are not the same:

| | `local` | `dev` | `prod` |
|---|---|---|---|
| app | http://localhost:5173 | http://localhost:5173 | **http://localhost:8080** |
| API, directly | http://localhost:8080 | http://localhost:8080 | not published — only through the edge |
| dashboards | — | http://localhost:3000 | http://localhost:3000 |

In `prod` there is no Vite dev server, so **5173 is dead by design**: the frontend is a
static bundle served by nginx behind the edge, and the edge is the only component with a
published port.

### The two Docker states are separate stacks

`dev` and `prod` are different Compose projects — `supercalc` and `supercalc-prod` — so they
have different volumes. Grafana in `prod` is therefore a *different instance*: same
dashboards, because those are provisioned from files, but its own database and an empty
Prometheus, Tempo and Loki. Metrics you generated in `dev` are not there, and that is the
isolation working rather than something being broken.

They also publish the same observability ports, so they cannot run at once. `make` refuses
with the reason instead of letting a container fail on a port bind, and `make down` stops
both.

---

## 5. Which state, and when

### `local` — nothing but your laptop

Both at once, in one terminal, with prefixed output and a single Ctrl-C:

```bash
make all local
```

Or one at a time, in separate terminals:

```bash
make frontend local     # Vite on http://localhost:5173, answering from MSW
```

```bash
make backend local      # the Go service on http://localhost:8080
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

One side at a time works here too — Compose starts each service's dependencies itself, so
`make backend dev` also brings up Postgres:

```bash
make frontend dev
```

```bash
make backend dev
```

```bash
make logs-api      # follow the service log
make psql          # a psql shell in the running database
make down          # stops both states; make down-v also drops their databases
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

Everything behind the edge proxy at http://localhost:8080 — the topology in [Architecture](#1-architecture).

**Only the edge publishes a port** — web, api and db are reachable on the Compose network
only, the same shape as a deployment behind an ingress. The images are the real ones: a
static bundle with no Node in it, a static binary in distroless with no shell.

This state catches the class of bugs that exist only in a built artifact — env vars inlined
at build time, a missing SPA fallback so deep links 404, a base image whose Go is older than
`go.mod` requires, migrations against an empty database.

### Watching the load balancer

The edge runs **two API replicas by default** (`API_REPLICAS` in `.env.docker`) and spreads
requests across them with `least_conn`. Every response carries the replica that produced it:

```bash
for i in $(seq 10); do curl -s -D- -o /dev/null localhost:8080/api/history | grep -i x-served-by; done
```

Two different container ids should alternate. The same id is also in `/healthz`, in every
log line, and on the **Requests by replica** panel of the overview dashboard — two lines
tracking each other is the balancer working.

Note this exists **only in the `prod` state**. In `dev` there is one replica and no edge at
all: Vite proxies straight to the service, because an extra hop buys nothing while you are
editing code.

Scale further and let the edge notice:

```bash
make scale n=4
```

nginx resolves the `api` hostname once at startup, so `scale` restarts the edge after
scaling. If a replica gets no traffic at all, that restart is the first thing to check.

Every replica runs migrations on boot, which is safe: golang-migrate takes a Postgres
advisory lock, so they serialize and only one migrates.

Neither app image bakes configuration in at build time — the web entrypoint renders
`/config.js` from container env, and Go reads env directly. The same images are promoted
from staging to production unchanged:

```bash
API_URL=https://api.staging.example.com make all prod
```

---

## 6. Using the calculator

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

## 7. API

Two endpoints, both under `/api`. Requests and responses are JSON; failures are
[RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) problem details with
`Content-Type: application/problem+json`.

Every response carries three headers: `X-Request-ID` (reused from the client if sent),
`X-Session-ID` (the session in force), and `X-Served-By` (which replica answered).

### `POST /api/calc`

```bash
curl -sX POST localhost:8080/api/calc \
  -H 'Content-Type: application/json' \
  -H 'X-Session-ID: 7f3d2a91-4c5e-4b8a-9d1f-2e6b8c4a0d13' \
  -d '{"expression":"550-90%"}'
```

```json
{
  "id": "1396d590-9f77-4996-953a-8fa643f41c19",
  "session_id": "7f3d2a91-4c5e-4b8a-9d1f-2e6b8c4a0d13",
  "expression": "550-90%",
  "result": 55,
  "created_at": "2026-07-31T12:08:16.543078+04:00"
}
```

`201 Created`. The session header is optional — without it the service mints an id and
returns it, which is how a browser with empty storage gets one.

A rejected expression:

```json
{
  "type": "about:blank",
  "title": "invalid request",
  "status": 400,
  "detail": "division by zero: invalid"
}
```

A rejected *request* also carries the offending fields:

```json
{
  "type": "about:blank",
  "title": "invalid request",
  "status": 400,
  "detail": "invalid: expression: required",
  "fields": [{ "field": "expression", "message": "required" }]
}
```

### `GET /api/history`

```bash
curl -s 'localhost:8080/api/history?limit=2' \
  -H 'X-Session-ID: 7f3d2a91-4c5e-4b8a-9d1f-2e6b8c4a0d13'
```

```json
{
  "session_id": "7f3d2a91-4c5e-4b8a-9d1f-2e6b8c4a0d13",
  "items": [
    {
      "id": "1396d590-9f77-4996-953a-8fa643f41c19",
      "session_id": "7f3d2a91-4c5e-4b8a-9d1f-2e6b8c4a0d13",
      "expression": "550-90%",
      "result": 55,
      "created_at": "2026-07-31T12:08:16.543078+04:00"
    }
  ]
}
```

`limit` defaults to 20 and is clamped to 100; a non-numeric value is a `400`. `items` is
always an array, never `null`.

### Probes

`GET /healthz` — liveness, dependency-free:

```json
{ "instance": "api-7c9f4b2e1a", "status": "ok", "version": "1.4.0" }
```

`GET /readyz` — readiness; pings the database and answers `503` when it cannot.

They are separate on purpose: a failing readiness probe takes the instance out of the load
balancer, a failing liveness probe restarts it. One endpoint for both means restart loops
whenever the database blips.

### Errors

| Status | When |
|---|---|
| `400` | malformed JSON, unknown field, empty or invalid expression, division by zero, √ of a negative, a result that is not finite, expression over 256 characters |
| `404` | reserved for lookups by id; nothing produces it yet |
| `409` | reserved for domain conflicts; nothing produces it yet |
| `500` | an internal fault. The body carries no detail — 5xx messages tend to contain queries and hostnames — and the cause is in the logs under the request's `trace_id` |
| `504` | an upstream deadline was exceeded |

---

## 8. Everyday commands

| | |
|---|---|
| `make init` | create the gitignored env files (safe to re-run) |
| `make all dev` | the whole system in Docker |
| `make all local` | both apps on the host, no Docker |
| `make test` | both test suites |
| `make coverage` | both suites with coverage, writes HTML reports |
| `make lint` | both linters |
| `make obs` | open Grafana |
| `make logs-api` / `logs-web` / `logs-edge` / `logs-otel` | follow one container |
| `make db` | Postgres alone, for host runs |
| `make psql` | psql in the running database |
| `make scale n=<N>` | rescale API replicas (prod) |
| `make down` / `down-v` | stop **both** states; `-v` also drops their databases |
| `make reinstall` | refresh container dependencies after changing `package.json` |
| `make clean` | remove build and test output |

Per-app targets live in `apps/api/Makefile` (`run-local`, `run-dev`, `build`, `test`,
`migrate-create`) and `apps/web/package.json`. The root Makefile owns anything spanning
containers.

---

## 9. Looking at what it's doing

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

## 10. Layout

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

## 11. Tests and linting

```bash
make test
```

```bash
make coverage
```

`coverage` runs both suites and writes HTML reports to `apps/api/coverage.html` and
`apps/web/coverage/index.html`.

| | Statements | Notes |
|---|---|---|
| Service, overall | **74%** | |
| `internal/domain` | 98% | the parser and its rules — 49 table-driven cases |
| `internal/adapter/http` | 91% | routing, validation, error mapping, sessions |
| `internal/adapter/inmem` | 98% | the fake that also powers local mode |
| `internal/usecase/calc` | 82% | |
| `internal/infra/config` | 78% | including "reports every problem at once" |
| `internal/adapter/postgres` | 0% | needs a database — `make test-integration`, tagged `integration`, runs it against a real Postgres via testcontainers |
| Frontend, overall | **86%** | 26 tests |
| `features/calc` | 91% | keypad behaviour, display, error paths, history |
| `shared/api` | 100% | session header, id adoption, problem+json mapping |

The frontend's uncovered remainder is composition — `providers.tsx`, `router.tsx`,
`RootLayout.tsx` — which contain no branching logic. They are left in the denominator rather
than excluded to flatter the number.

Service tests use the real router over in-memory repositories, so routing, middleware and
error mapping are exercised rather than mocked around. Frontend tests use the same MSW
handlers local mode uses — one mock definition serving both is what stops them drifting.

`golangci-lint` is not vendored; install it separately for `make lint` on the Go side.

---

## 12. Troubleshooting

| Symptom | Cause |
|---|---|
| `make all dev` fails immediately | `.env.docker` was not created — run `make init` |
| `Ports are not available: … bind: address already in use` | something on the host holds the port. Usually a leftover from `make backend local`: `go run` compiles to a cache directory, so the process shows up as plain `api` and survives killing the `go run` parent. Find it with `lsof -nP -iTCP:8080 -sTCP:LISTEN`, or clear them all with `pkill -f 'go-build.*/api'` |
| `go mod download` fails with `go.mod requires go >= X` | the `golang:` base image in `apps/api/docker/Dockerfile*` is older than the `go` directive in `go.mod`. A `tool` dependency can raise that directive — `air` is why the floor is 1.26 |
| Port 5173 is open but nothing loads | `server.host: true` missing in `vite.config.ts` — Vite listens on `127.0.0.1` inside the container |
| `api` never becomes healthy | it isn't answering `/healthz`, or migrations failed — `make logs-api` |
| `make all prod` starts `api`, `db` and Grafana but nothing on :8080 | `edge` waits for `api: service_healthy`, so a broken container healthcheck stops it silently — the service's own logs look perfect. Check with `docker compose --env-file .env.docker -f docker-compose.prod.yml ps`: an api replica stuck at `starting`/`unhealthy` is the cause |
| `Cannot find package '…'` or `UNRESOLVED_IMPORT` in the `web` container after adding a dependency | its `node_modules` is an anonymous volume and survives `up --build`, so a rebuilt image is mounted over with the old packages. `make reinstall` |
| `/orders/42` 404s on reload in prod | `try_files ... /index.html` missing from the nginx config |
| Users see a stale version after deploy | `index.html` got cached — it must be served `no-cache` |
| `501 not recorded` in local mode | the expression isn't in `apps/web/src/mocks/fixtures/calculations.ts` — add it, or use `make all dev` |
| A dashboard number looks stuck | check the raw counter before suspecting the service: `curl -s localhost:9090/api/v1/query --data-urlencode 'query=supercalc_domain_events_total' \| python3 -m json.tool`. If that value moves and the panel does not, the panel is wrong. Note every number lags by up to 30s — the SDK exports every 15s and Prometheus scrapes every 15s |
| A rate panel sits at zero while you click | `rate()` over hand-driven traffic is ~0.03/s, which rounds to 0.00. The domain-event panels show the counter itself for this reason |
| No traces in Tempo | `OTEL_EXPORTER_OTLP_ENDPOINT` unset, collector down (`make logs-otel`), sample ratio 0, or the process exited without flushing |
| Exemplar diamonds never appear | needs all three: measurement recorded inside a sampled span, collector `enable_open_metrics`, Prometheus `--enable-feature=exemplar-storage` |
| Log lines have no `trace_id` | the call used `Info` instead of `InfoContext`, so the handler never saw a context |
| Prometheus memory climbing | cardinality leak — an id ended up as a metric label; find it with `topk(10, count by (__name__)({__name__=~".+"}))` |
| Tempo or Loki crash-loops on first start | volume permissions; both run as `user: "0"` locally for this reason |
| `edge` exits at startup | `nginx -t` failed — the reason is the first line of `make logs-edge` |
| Traffic still hits only the old replicas after scaling | the edge resolved `api` at startup; use `make scale n=<N>` |

---

## 13. Design decisions

The reasoning behind the choices most likely to be questioned.

**All arithmetic lives on the server.** The frontend sends and renders, nothing else — one
implementation of the rules, in one language. That is also why mock mode replays *recorded*
responses rather than computing: a second parser in TypeScript would drift from the Go one
silently, and `no-eval`/`no-new-func` are lint errors so the shortcut cannot return.

**A hand-written recursive-descent parser, not `eval` or a library.** The input arrives
over the network. Handing user text to an interpreter is how a calculator grows remote code
execution, and a 200-line parser is easier to audit than a dependency.

**Three operations are pinned down explicitly**, because calculators genuinely disagree:
`^` is right-associative and looser than the unary sign (`-2^2` is −4); `√` takes the
smallest thing that follows; `%` is "percent of the left operand" for `+` and `−`
(`550-90%` is 55) and plain ÷100 elsewhere. All three are stated in the parser's doc comment
and covered by tests, so the behaviour is a decision rather than an accident.

**Layered service — `domain ← usecase ← adapter`.** The payoff is concrete rather than
architectural: the same ports have a Postgres implementation and an in-memory one, selected
by a single `switch` in `main`, which is what makes the dependency-free run state possible
and what makes handler tests fast.

**Errors are sentinel values wrapped by category.** One place maps them to status codes, so
adding a domain error needs no change to any handler.

**Validation is a `Validate() error` method, not struct tags.** Rules stay checkable by the
compiler, greppable, and testable, and `errors.Join` reports every problem at once.

**The session id is generated by whichever side sees the request first** and stored by both.
It groups history and nothing more — it is not authentication, and the code says so where
someone might assume otherwise.

**Telemetry is instrumented at boundaries, and is always on.** A new endpoint is observable
because it passes through the middleware, not because its author remembered. Running the
stack in every Docker state means the pipeline is exercised daily rather than first tested
during an incident.

**Three run states, one vocabulary.** `local` needs nothing, `dev` is the only honest check
of SQL and the contract, `prod` runs the real artifacts. The service's own `APP_MODE` uses
the same three words, so nothing means two things.

---

## 14. How we build things here

The conventions this repo follows, and the reasoning behind them:

- [FRONTEND-REACTJS.md](FRONTEND-REACTJS.md) — React architecture, state, data, run modes
- [BACKEND-GOLANG.md](BACKEND-GOLANG.md) — Go layering, errors, ports, SQL, migrations
- [OBSERVABILITY.md](OBSERVABILITY.md) — instrumentation, metrics, tracing, alerting

They are also installed as skills in `.claude/skills/`, so they apply automatically when
working in this repository with Claude Code.
