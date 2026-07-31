# Observability Guide

How we instrument backends so that a graph which looks wrong leads to the request that
caused it. This is the written form of the `observability` skill.

Related: [BACKEND-GOLANG.md](BACKEND-GOLANG.md) · [FRONTEND-REACTJS.md](FRONTEND-REACTJS.md)
· running the stack: [README.md](README.md#observability)

**Contents**

1. [The two ideas](#1-the-two-ideas)
2. [Non-negotiables](#2-non-negotiables)
3. [Signals](#3-signals)
4. [The stack](#4-the-stack)
5. [Instrumenting Go](#5-instrumenting-go)
6. [Dashboards and alerts](#6-dashboards-and-alerts)
7. [Debugging with it](#7-debugging-with-it)
8. [Anti-patterns](#8-anti-patterns)
9. [Review checklist](#9-review-checklist)

---

## 1. The two ideas

The goal is not "we have logs, metrics and traces". It is: **from a graph that looks wrong,
reach the specific request that caused it in two clicks.** Three disconnected systems cost
money and answer nothing.

### Instrument boundaries, not functions

Nobody remembers to add a counter. But every request already crosses the same four
boundaries, and there are few of them:

| Boundary | What it emits automatically |
|---|---|
| HTTP middleware | RED metrics per route, root span, `trace_id` in every log line |
| usecase method | one span per operation, domain events as span events |
| repository / pgx | span per query, pool metrics, slow-query detection |
| outbound client | span, metrics, trace context propagated downstream |

A new endpoint becomes observable by passing through the middleware, not by its author
remembering. This is the concrete payoff of the layering in
[BACKEND-GOLANG.md](BACKEND-GOLANG.md) — the edges already exist, so there are few places to
instrument and none to forget.

### Correlation is the product

`X-Request-ID` from the edge → `trace_id` → stamped on every log line → carried into metrics
as exemplars. If a signal can't be joined to the other two, it is decoration.

---

## 2. Non-negotiables

- **One SDK: OpenTelemetry.** Instrument once; the exporter is configuration. Changing
  vendor must never be a code change.
- **`trace_id` and `span_id` on every log record**, injected by a `slog.Handler` reading the
  span from `ctx` — never passed by hand.
- **Route templates, never raw paths, in metric labels.** `/api/orders/{id}`, not
  `/api/orders/8f3c…`. Go 1.23+ gives `r.Pattern` for exactly this.
- **No unbounded label values.** No `user_id`, `order_id`, email, raw URL or error message as
  a metric attribute. One careless label multiplies series without limit and takes
  Prometheus down. High-cardinality identifiers belong on **spans** and in **logs**, where
  they cost nothing.
- **Semantic conventions over invented names.** `http.server.request.duration`, not
  `api_latency_ms`.
- **Errors are recorded on the span**, not just logged: `span.RecordError(err)` plus
  `span.SetStatus(codes.Error, …)`. A trace that doesn't show its own failure is useless
  during an incident.
- **Telemetry never breaks the request.** Exporters are async and best-effort; a dead
  collector degrades observability, never availability. That is why `api` has no
  `depends_on` for the collector.
- **Probes touch nothing.** `/healthz` and `/readyz` stay dependency-free, out of the RED
  metrics, and out of every middleware that creates state. Docker probes each replica
  every 30 seconds forever: wrap session handling around the whole mux and the probes
  mint sessions, write rows, and make "how many people started today" count container
  health checks. Register the middleware per route, not around the router.

---

## 3. Signals

### Choosing one

| You need to answer | Use | Cost per unique value |
|---|---|---|
| Is it broken, how badly, since when | **metric** | high — every label combination is a stored series forever |
| Why was *this* request slow | **trace** | low — sampled, attributes are free-form |
| What exactly happened, in order | **log** | low — indexed by labels, searched by content |

That table *is* the cardinality rule: identifiers go on traces and logs, never on metrics.
`order_id` as a metric label with 100k orders is 100k series; as a span attribute it is free
and more useful, because traces can be filtered by it.

### RED — anything serving requests

One histogram gives all three:

```
http.server.request.duration{http.route, http.request.method, http.response.status_code}
```

Apply it to every request-handling surface, not just HTTP: queue consumers, cron jobs. A
background job with no error-rate metric fails silently for weeks.

### USE — resources

Utilisation, Saturation, Errors. The saturation ones are the ones people skip:

| Resource | Metrics |
|---|---|
| DB pool | in use, max, **acquires that had to wait** |
| Goroutines | count (a steady climb is a leak) |
| Heap | allocated, GC pause and frequency |
| Outbound HTTP | in-flight, timeouts |

`db_client_connections_wait_count` climbing while query latency looks normal is pool
exhaustion — requests queue before ever reaching Postgres, and no database metric shows it.

### Naming

Dotted OTel namespaces, base units (seconds, bytes — never `_ms` in the name), product
prefix for domain metrics (`supercalc.order.cancelled`), counters named for the thing counted
rather than the act. The Prometheus exporter converts dots to underscores and appends
`_total`/`_seconds`, so `http.server.request.duration` is queried as
`http_server_request_duration_seconds`. OTel names in code, Prometheus names in queries.

### Attributes

**Allowed on metrics** — closed sets known at deploy time: route template, method, status
code, operation name, queue name, error *category*.

**Forbidden on metrics** — user/order/session id, email, raw path, error message or stack,
SQL text, free-form input.

**Encouraged on spans** — exactly those forbidden values.

For "errors by reason", map to a small closed enum (`timeout`, `conflict`, `validation`,
`upstream`, `internal`) instead of using the error string.

### Domain events

Business facts: `order.created`, `order.cancelled`, `payment.failed`. Three destinations,
and the choice is not arbitrary:

| Destination | When | Why |
|---|---|---|
| **Counter** | the business would notice it stopping | graphable, alertable |
| **Span event** | it explains a request's behavior | appears in the trace at the right moment |
| **Log line** | someone will search for it by id | greppable, full context |

Most events deserve all three, emitted from **one call site** — otherwise the counter gets
added and the log line drifts away over the next six months.

```go
func (e *Events) Emit(ctx context.Context, name string, attrs ...attribute.KeyValue) {
	e.counter.Add(ctx, 1, metric.WithAttributes(attribute.String("event.name", name)))
	trace.SpanFromContext(ctx).AddEvent(name, trace.WithAttributes(attrs...))
	e.log.InfoContext(ctx, "domain event", slog.String("event", name) /* … */)
}
```

`name` must come from a closed set of constants in `internal/domain` — it becomes a metric
attribute, so a generated name is a cardinality leak. Only `event.name` goes to the counter;
identifiers ride on the span and the log.

### Sampling

| Environment | Setting |
|---|---|
| mock / local | `1.0` — traces are the point of running locally |
| staging | `1.0`, or `0.5` under load testing |
| production | `0.05–0.1` head sampling **plus tail sampling for errors and slow requests** |

Head sampling alone throws away what you most want: errors are rare, so 5% keeps 5% of them.
Tail sampling in the collector sees the finished trace and keeps 100% of errors and slow
requests. Always `ParentBased` — a child service deciding for itself produces traces with
holes, which look like the missing service is the bottleneck.

---

## 4. The stack

```
Go service ──OTLP/gRPC :4317──▶ OTel Collector ──▶ Prometheus  :9090   metrics + exemplars
     │                                │──────────▶ Tempo       :3200   traces
     └── stdout JSON                  └──────────▶ Loki        :3100   logs
                                                       ▼
                                                   Grafana     :3000
```

Configs live in `infra/observability/` and are included into both compose files, so the
stack runs in modes 2 and 3. Cost is roughly 1.5–2 GB of RAM — the deliberate price of
having it always on, because telemetry you only enable during an incident is telemetry you
have never tested.

### Why the collector is in the path even locally

One container, three things that would otherwise be code changes: **sampling policy** (tail
sampling needs a component that sees whole traces; the service cannot), **redaction** (a PII
attribute that slipped through is dropped centrally without a deploy), and **routing**
(swapping Grafana for a SaaS backend is an exporter block).

### Logs go to two places on purpose

stdout keeps `docker compose logs` and post-mortem forensics working when the collector is
down; OTLP gives structured, queryable, trace-linked logs. Picking only one costs you the
other exactly when you need it.

### The correlation wiring

Three stanzas in `infra/observability/grafana/provisioning/datasources/datasources.yaml`
turn three databases into one tool:

| Link | Mechanism |
|---|---|
| metric → trace | `exemplarTraceIdDestinations` on the Prometheus datasource |
| trace → logs | `tracesToLogsV2` with `filterByTraceID` on Tempo |
| log → trace | `derivedFields` matching `trace_id` on Loki |

Two details that silently break it: `spanStartTimeShift`/`spanEndTimeShift` must give Loki a
time window, or it is queried for an instant and returns nothing (reading as "this request
produced no logs"); and `$${__value.raw}` needs the doubled `$` because Compose interpolates
a single one before Grafana ever sees the file.

Exemplars need **all three** of: the measurement recorded inside a sampled span with the
request context, the collector exporting with `enable_open_metrics`, and Prometheus started
with `--enable-feature=exemplar-storage`. Miss one and the graphs still look right — the
diamonds just never appear.

### Local-only compromises

Grafana runs with anonymous admin; Tempo and Loki run as `user: "0"` because a fresh named
volume is root-owned and their images run as uid 10001. Everything binds to `127.0.0.1`.
None of this is production monitoring: single replica, no replication, no backups. In
production the storage blocks become object storage and the auth comes back.

---

## 5. Instrumenting Go

Everything lives in `internal/infra/observability/`. `domain` and `usecase` never import it,
beyond the tracer/meter handles they are given.

### Setup

`observability.Setup(ctx, cfg)` builds the tracer, meter and logger providers over OTLP and
returns a shutdown func. Run it before exit, or the last batch is lost — which is exactly
the batch describing the crash you are investigating. Give shutdown its own
`context.Background()` with a timeout; the request context is already cancelled by then.

**An empty `OTLPEndpoint` returns no-op providers.** That is what keeps `make backend local`
runnable with no collector: instrumentation calls still compile and execute, they just go
nowhere. Guarding every call site with `if tracer != nil` would be noise in every file
forever.

**The semconv version must match the one the SDK's `resource.Default()` declares.**
`resource.Merge` refuses to combine two resources with different Schema URLs and fails at
startup with `conflicting Schema URL: …/1.41.0 and …/1.26.0`. After any otel upgrade:

```bash
grep -r 'semconv/v' $(go list -m -f '{{.Dir}}' go.opentelemetry.io/otel/sdk)/resource
```

This one is worth a test, because the no-op path returns before touching resources — so
every other test passes while the real startup path is broken. One test that calls `Setup`
with an endpoint set covers it; the OTLP exporters connect lazily, so no collector is
needed.

### Logging

A `traceHandler` stamps `trace_id`/`span_id` from the span in `ctx`, wrapping a fan-out
handler that writes to stdout JSON and the OTLP bridge.

Two traps, both silent:

- Forgetting `WithAttrs`/`WithGroup` on the wrapper drops every attribute added via
  `logger.With(...)` — visible only in production logs.
- `slog.Record` shares its attribute backing array, so a fan-out must pass `r.Clone()` to
  each handler or attributes corrupt each other.

Use `InfoContext`/`ErrorContext`, never `Info`/`Error`. Without a context the handler never
sees the span, and the line lands in Loki with no `trace_id` — unlinkable.

### HTTP

Routes are registered through a wrapper, so `r.Pattern` is already set when the middleware
runs and the metric label is a route template rather than a path full of ids. The middleware
records the duration histogram, the in-flight counter, renames the span to
`METHOD /route`, and sets span status on 5xx. Probes are excluded.

The status-code recorder must not hide `http.Flusher`, `http.Hijacker` or `io.ReaderFrom`
from the handler — a naive wrapper silently breaks streaming and websockets. Use
`felixge/httpsnoop`, which exists for this.

`duration.Record(ctx, …)` must receive the **request** context: that is how the SDK attaches
the exemplar linking the metric to the trace.

### Database and outbound

`cfg.ConnConfig.Tracer = otelpgx.NewTracer()` on the pgx pool config gives a span per query.
Pool saturation goes in as observable gauges from `pool.Stat()`. Never put SQL literal values
in a span attribute — user data, and every query becomes a distinct string.

`Transport: otelhttp.NewTransport(http.DefaultTransport)` on outbound clients propagates
`traceparent`, so a slow dependency shows up as a child span instead of unexplained gap time.

### Testing telemetry

Use the in-memory exporters (`tracetest.NewSpanRecorder`) to assert on the handful of spans
and metrics that alerts depend on. An alert wired to a metric nobody emits any more is worse
than no alert.

---

## 6. Dashboards and alerts

### Three dashboards, no more

1. **Service RED** — request rate, error ratio, p50/p95/p99 with exemplars, in-flight,
   slowest routes. The one opened during an incident.
   (`infra/observability/grafana/dashboards/api-red.json`)
2. **Resources (USE)** — pool in use vs max and wait count, goroutines, heap, GC, outbound
   latency. The "why" behind the RED graphs.
3. **Business** — one panel per domain event counter. This is the dashboard that catches the
   deploy which broke nothing technically and stopped all sales: RED green, business flat.

A wall of forty panels is browsed, not read. Dashboards are provisioned from files in git,
never authored in the UI — one that lives only in Grafana's database disappears with the
volume and can't be reviewed in a pull request.

### Alert on symptoms, not causes

High CPU is not an incident; a slow checkout is. Alert on error rate, latency, saturation
and business events stopping. CPU, memory and goroutine count belong on dashboards, as the
explanation you reach for *after* a symptom alert fires.

### Burn-rate alerting

A fixed threshold ("errors > 1%") fires on a five-second blip at 3 a.m. and stays quiet
through a slow bleed that eats the month's budget. Burn rate asks instead: at this rate, how
fast is the error budget going?

With a 99.9% target (0.1% budget), two windows — the standard Google SRE pair:

| Alert | Condition | Meaning | Severity |
|---|---|---|---|
| `ErrorBudgetFastBurn` | 14.4× budget rate over 1h | budget gone in ~2 days | page |
| `ErrorBudgetSlowBurn` | 6× over 6h | gone in ~5 days, unnoticed | ticket |

Plus `LatencyP99Degraded`, `DBPoolSaturated`, `TelemetryPipelineDown` and `NoOrdersCreated`.
All in `infra/observability/prometheus/alerts.yml`, reviewed like code.

### Hygiene

Every alert carries a runbook link. Everything has a `for:`, or one scrape gap pages someone.
Two severities only — a third means the first two aren't trusted. Delete alerts that never
fire and alerts that always fire; both are lying.

---

## 7. Debugging with it

The path is fixed, and the stack is configured so each arrow is a click:

1. **Alert fires** — burn rate on the SLO, a symptom. Resist guessing; the next four steps
   take two minutes.
2. **RED dashboard**, narrowed to the alert window. One route → a code path. Every route → a
   shared dependency. Rate dropped *and* errors rose → something upstream fails before
   reaching you.
3. **Click an exemplar** — the diamond under the spike is a real request from that moment.
   Lands in Tempo on that trace. No ids typed.
4. **Read the span tree.**

   | What the trace shows | Usual cause |
   |---|---|
   | one DB span dominates | missing index, lock contention, a query that grew with the table |
   | many small DB spans | N+1 — a loop calling the repository |
   | gap between spans | something uninstrumented: pool acquire, GC, CPU starvation |
   | outbound span slow | a dependency; check whether its trace continues |
   | span short, total long | time spent before the handler — the edge, or a queue |

5. **Jump to logs** filtered by `trace_id` — that request's lines, not everything that
   happened that second.
6. **Confirm on the metric** before fixing. One slow trace can be a coincidence.

### Shapes worth recognising

- **"The database is slow" but DB spans look normal** — check the pool wait count. Requests
  are queuing for a *connection*.
- **Errors up, latency down** — something fails fast. Fast failures pull the average down,
  which is why alerting on average latency misses whole classes of incident.
- **p99 up, p50 flat** — a subset: one tenant, one big account, a cold path. Filter traces by
  span attributes; the identifiers deliberately kept off metrics are what make this possible.
- **Everything green, business flat** — the request succeeds and does nothing. Usually a
  contract break.

### Rehearse it

Before trusting any of this, break things on purpose in the dev state: add a 2-second sleep in one
handler (p99 moves, an exemplar appears, the trace shows the sleep); return a 500 (error
panel and burn-rate alert fire); set the pool to one connection under concurrency (wait count
climbs); **stop the collector** (the service keeps serving traffic and stdout logs continue).

The last one matters most. Telemetry that can take the service down is worse than none.

---

## 8. Anti-patterns

| Smell | Instead |
|---|---|
| `user_id` / `order_id` as a metric label | span attribute or log field |
| Raw path in `http.route` | route template (`r.Pattern`) |
| `log.Printf` in a handler | `logger.From(ctx).InfoContext(...)` |
| `Info` instead of `InfoContext` | the context is what carries the span |
| Logging an error *and* returning it up | record once, at the boundary that handles it |
| A span per function | spans at layer boundaries; attributes for detail |
| `time.Since` timings logged as text | a histogram |
| Full SQL with values as a span attribute | statement without literals, plus `db.operation` |
| 100% sampling in production | parent-based ratio + tail sampling for errors |
| Alerting on CPU | alert on symptoms: error rate, latency, saturation |
| `/metrics` on the public port | internal port, or blocked at the edge |
| Secrets or PII in span attributes | don't emit them; redact in the collector as a backstop |
| Dashboard authored in the Grafana UI | a JSON file in git |

---

## 9. Review checklist

- [ ] New endpoint goes through the instrumented registration wrapper
- [ ] No identifier, email or free-form string used as a metric attribute
- [ ] Metric names follow OTel semantic conventions, base units
- [ ] Every log call in a request path uses the `…Context` variant
- [ ] Errors recorded on the span (`RecordError` + `SetStatus`), not only logged
- [ ] Domain events emitted through the single helper, name from the closed constant set
- [ ] Spans opened at layer boundaries, not per function
- [ ] Background jobs and consumers instrumented — no middleware covers them
- [ ] Alerts reference symptoms and carry a runbook link
- [ ] Dashboard changes committed as JSON, not left in the UI
- [ ] Service still starts and serves with the collector stopped
