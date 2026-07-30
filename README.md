# s-calc

Monorepo: a React 19 frontend and a Go HTTP service.

Engineering rules: [FRONTEND-REACTJS.md](FRONTEND-REACTJS.md) ·
[BACKEND-GOLANG.md](BACKEND-GOLANG.md) · [OBSERVABILITY.md](OBSERVABILITY.md)

## Layout

```
apps/
  web/                 React 19 + TypeScript + Vite
    docker/            Dockerfile, Dockerfile.dev, nginx, entrypoint, config template
    .env .env.mock .env.development .env.production
  api/                 Go HTTP service
    cmd/api/           entry point
    internal/          domain / usecase / adapter / infra
    api/openapi.yaml   the contract
    db/query/          SQL for sqlc
    migrations/        golang-migrate
    docker/  Makefile  sqlc.yaml  oapi-codegen.yaml  .golangci.yml
infra/
  nginx/               edge reverse proxy + load balancer (mode 3)
  observability/       OTel Collector, Prometheus, Tempo, Loki, Grafana (modes 2 and 3)
docker-compose.yml       mode 2 — web + api + db
docker-compose.prod.yml  mode 3 — edge + web + api replicas + db
Makefile                 entry point for all three modes
.env.docker.example      Compose values (ports, DB password, image tags, replicas)
```

Each app owns its own `docker/` and `.env*`; the root owns everything that spans both.

## Requirements

- Node.js 22+, Go 1.25+
- Docker Desktop (for modes 2 and 3)

## Setup

```bash
cp .env.docker.example .env.docker
```

`.env.docker` is not committed — it holds the database password, ports, and image tags.

---

## Three run modes

There are exactly three, and they are the same in every project of ours. This is not
infrastructure tidiness — it is a working tool. Mock mode keeps each side moving when the
other is down or unwritten; local mode is the only place the API contract and the SQL are
really checked; production mode catches the class of bugs that exist only in a built
artifact (inlined env vars, SPA fallback, `index.html` caching, a static binary that won't
run, migrations against an empty database).

Run `make` with no arguments to list every target.

### Mode 1 — mocks, no Docker

```bash
make mock-web
```

```bash
make mock-api
```

The frontend serves itself from MSW handlers in `apps/web/src/mocks/`; the service uses
in-memory repositories from `apps/api/internal/adapter/inmem/`. Neither needs a database,
a network, or the other side. Use this for UI work, for a feature whose API isn't ready,
offline, and for predictable demos.

**Rule: mocks change in the same commit as the code they mirror.** A drifted mock is worse
than no mock, because it produces confident, wrong work.

### Mode 2 — local, everything real

```bash
make dev
```

Compose starts Postgres, the Go service (live reload via `air`, migrations applied at
startup) and the Vite dev server (HMR). Vite proxies `/api` to `http://api:8080` inside the
Compose network, so the browser stays on a single origin and CORS never comes up.

- web → http://localhost:5173
- api → http://localhost:8080

```bash
make logs-api      # follow service logs
make psql          # psql into the running database
make down          # stop; make down-v also drops the database volume
```

**If Docker file-watching is slow (common on macOS)**, run the containers you need and the
app you're editing on the host — the URLs and the proxy are identical either way.

### Mode 3 — production artifacts

```bash
make prod
```

Everything → http://localhost:8080.

```
browser → edge (nginx)
            ├── /      → web   (static bundle, nginx)
            └── /api/  → api   (Go, N replicas, least_conn balanced)
                           └──→ db (postgres, internal only)
```

All three images are built exactly as they ship: the frontend as a static bundle behind
nginx (no Node in the image), the service as a static binary in distroless (no shell, no
package manager), the edge as nginx with its config baked in. **Only the edge publishes a
port** — web, api and db are reachable on the compose network only, which is the same shape
as a real deployment behind an ingress.

The edge is where cross-cutting concerns live, so they exist in exactly one place: load
balancing, rate limiting (`RATE_LIMIT_RPS` per client IP), request-id correlation,
forwarded headers, and later TLS termination. The static container serves files and nothing
else — it deliberately has no `/api` block, because routing defined in two places is the
first thing to go stale.

Rescale the API and let the edge pick it up:

```bash
make prod-scale n=4
```

nginx resolves the `api` hostname **once at startup**, so new replicas are invisible until
it restarts — that's what `prod-scale` does after scaling. The alternative (re-resolving via
`resolver` and a variable `proxy_pass`) would cost upstream keepalive, `least_conn` and
passive health checks, which matter more here than automatic rescaling does.

Every replica runs migrations at startup. That is safe: golang-migrate takes a Postgres
advisory lock, so the replicas serialize and only one actually migrates.

Neither app image bakes environment values in at build time. The web entrypoint renders
`/config.js` from container env at startup; Go reads env directly. The same images are
promoted from staging to production without a rebuild:

```bash
API_URL=https://api.staging.example.com make prod
```

---

## Environment variables

| File | In git | Purpose |
|---|---|---|
| `.env.docker` | **no** | Compose wiring: ports, DB password, image tags, replicas, rate limits |
| `.env.docker.example` | yes | template for the above |
| `apps/web/.env` | yes | frontend defaults shared by every mode |
| `apps/web/.env.mock` `.env.development` `.env.production` | yes | per-mode frontend settings |
| `apps/web/.env.local` | **no** | personal frontend overrides |
| `apps/api/.env.example` | yes | every variable the service understands |
| `apps/api/.env.mock` | yes | `APP_MODE=mock`, no DSN |
| `apps/api/.env` | **no** | personal service overrides |

The two apps deliberately disagree about `.env`: Vite layers `.env.<mode>` on top of a
committed `.env`, while the Go service reads the environment directly and keeps its
committed template in `.env.example`. `.gitignore` encodes exactly this.

⚠️ Only `VITE_`-prefixed variables reach the browser, and they reach it in cleartext —
visible in devtools. Never put a secret there. Anything that must stay secret lives behind
the service.

---

## Observability

The telemetry stack runs in **both** mode 2 and mode 3 — always on, so the pipeline is
exercised daily rather than first tested during an incident. It costs roughly 1.5–2 GB of
RAM.

```bash
make obs
```

| | URL |
|---|---|
| Grafana (dashboards) | http://localhost:3000 |
| Prometheus | http://localhost:9090 |
| Tempo | http://localhost:3200 |
| Loki | http://localhost:3100 |

```
Go service ──OTLP──▶ OTel Collector ──▶ Prometheus (metrics + exemplars)
     │                     ├──────────▶ Tempo      (traces)
     └── stdout JSON       └──────────▶ Loki       (logs)
```

Everything is bound to `127.0.0.1` and nothing is authenticated — Grafana runs with
anonymous admin, which is acceptable locally and nowhere else.

The debugging path is one chain of clicks: **latency spike → exemplar diamond → the trace
that caused it → that request's log lines**, filtered by `trace_id`. If any step needs
copying an id by hand, the datasource provisioning in
`infra/observability/grafana/provisioning/` is wrong.

Instrumentation is applied at boundaries — HTTP middleware, pgx, outbound clients — so a
new endpoint is observable by passing through the middleware, not because its author
remembered. Rules for what to measure, cardinality limits, sampling, alerting and the
incident path are in [OBSERVABILITY.md](OBSERVABILITY.md).

Logs go to stdout **and** OTLP: `docker compose logs` keeps working and survives a
collector outage, while Loki gets the structured, trace-linked copy.

---

## Quality

```bash
make test
```

```bash
make lint
```

Frontend: Vitest + Testing Library, Playwright for E2E. Service: `go test -race`, with
repository tests tagged `integration` running against a real Postgres via testcontainers.

---

## Troubleshooting

| Symptom | Cause |
|---|---|
| `make dev` fails immediately | `.env.docker` was not copied |
| Port 5173 is open but nothing loads | `server.host: true` missing in `vite.config.ts` — Vite listens on `127.0.0.1` inside the container |
| `api` never becomes healthy | the service isn't answering `/healthz`, or migrations failed — check `make logs-api` |
| Everything breaks after `npm i` on the host | rebuild: `docker compose --env-file .env.docker build --no-cache web` |
| `/orders/42` 404s on reload in mode 3 | `try_files ... /index.html` missing from the nginx config |
| Users see a stale version after deploy | `index.html` got cached — it must be served `no-cache` |
| A request escapes to the network in mock mode | no MSW handler for it |
| Service starts, then fails on the first request | config validated too late — it must fail at startup |
| `edge` exits at startup | `nginx -t` failed — the reason is the first line of `make logs-edge` |
| Traffic still hits only the old replicas after scaling | the edge resolved `api` at startup; use `make prod-scale n=<N>` |
| 429 responses under normal use | `RATE_LIMIT_RPS` / `RATE_LIMIT_BURST` too low for the traffic shape |
| Client IP is the edge's address in service logs | read `X-Forwarded-For` / `X-Real-IP`, not `RemoteAddr` |
| No traces in Tempo | `OTEL_EXPORTER_OTLP_ENDPOINT` unset, collector down (`make logs-otel`), sample ratio 0, or the process exited without flushing |
| Exemplar diamonds never appear | needs all three: measurement recorded inside a sampled span, collector `enable_open_metrics`, Prometheus `--enable-feature=exemplar-storage` |
| Log lines have no `trace_id` | the call used `Info` instead of `InfoContext`, so the handler never saw a context |
| Prometheus memory climbing | cardinality leak — an id ended up as a metric label; find it with `topk(10, count by (__name__)({__name__=~".+"}))` |
| Tempo or Loki crash-loops on first start | volume permissions; both run as `user: "0"` locally for this reason |
