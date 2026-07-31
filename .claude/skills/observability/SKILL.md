---
name: observability
description: Instrument Go backends so every request, query and domain event produces correlated telemetry — OpenTelemetry traces, OTel metrics, and slog logs carrying trace_id, shipped through an OTel Collector into Prometheus + Tempo + Loki with Grafana on top. Covers boundary instrumentation (HTTP middleware, pgx, outbound clients), RED/USE metrics, metric naming and cardinality limits, domain events, sampling, dashboards, SLO burn-rate alerts, and the debugging path from alert to trace to log line. Use this skill whenever the user adds logging, metrics, tracing, monitoring, dashboards, or alerts; asks why a service is slow, how to debug a production incident, or how to see what a service is doing; mentions OpenTelemetry, OTLP, Prometheus, Grafana, Tempo, Loki, Jaeger, slog, span, trace, metric, SLO or p99; or adds an endpoint, query or background job that needs to be observable — even when they only say "logging", "monitoring", or "why is this slow".
---

# Observability for Go Backends

The goal is not "we have logs, metrics and traces". It is: **from a graph that looks wrong,
reach the specific request that caused it in two clicks.** Three disconnected systems cost
money and answer nothing. Everything below exists to serve that one path.

## The two ideas that matter

**1. Instrument boundaries, not functions.** Nobody remembers to add a counter. But every
request already crosses the same four boundaries, and there are few of them:

| Boundary | What it emits automatically |
|---|---|
| HTTP middleware | RED metrics per route, root span, `trace_id` in every log line |
| usecase method | one span per operation, domain events as span events |
| repository / pgx | span per query, pool metrics, slow-query detection |
| outbound client | span, metrics, trace context propagated downstream |

A new endpoint becomes observable by passing through the middleware, not by its author
remembering. This is the concrete payoff of having layers with clear edges — see the
`modern-golang` skill for the layout this assumes.

**2. Correlation is the product.** `X-Request-ID` from the edge → `trace_id` → stamped on
every log line → carried into metrics as exemplars. If a signal can't be joined to the
other two, it is decoration.

## Non-negotiables

- **One SDK: OpenTelemetry.** Instrument once; the exporter is configuration. Vendor
  choice must never be a code change.
- **`trace_id` and `span_id` on every log record**, injected by a `slog.Handler` that reads
  the span from `ctx` — never passed by hand.
- **Route templates, never raw paths, in metric labels.** `/api/orders/{id}`, not
  `/api/orders/8f3c…`. Go 1.23+ gives you `r.Pattern` for exactly this.
- **No unbounded label values.** No `user_id`, `order_id`, email, raw URL, or error message
  as a metric attribute. One careless label multiplies series count without limit and takes
  Prometheus down. High-cardinality identifiers belong on **spans** and in **logs**, where
  they're free.
- **Semantic conventions over invented names.** `http.server.request.duration`, not
  `api_latency_ms`. Dashboards, alerts and vendor integrations key off the standard names.
- **Errors are recorded on the span**, not just logged: `span.RecordError(err)` plus
  `span.SetStatus(codes.Error, ...)`. A trace that doesn't show its own failure is useless
  during an incident.
- **Telemetry never breaks the request.** Exporters are async and best-effort; a dead
  collector degrades observability, never availability.
- **Probes touch nothing.** `/healthz` and `/readyz` stay dependency-free, unscraped, and
  outside any middleware that creates state — a container probe every 30 seconds is
  enough to fill a table and ruin a business metric. `/metrics` is separate.

## Signals: what to emit and where

| Question | Signal | Example |
|---|---|---|
| Is it broken, and how badly? | metrics | error rate per route, p99 latency |
| Why is this one request slow? | traces | span tree with DB timings |
| What exactly happened? | logs | structured record with `trace_id` |
| Did the business thing occur? | domain events | `order.cancelled` — span event **and** counter |

**Domain events** deserve the explicit rule, because they're what people get wrong: an
event that matters to the business gets a **counter** (so it can be graphed and alerted);
an event that matters for debugging gets a **span event** (so it appears in the trace at
the right moment); an event someone will grep for gets a **log line**. Most important
events get all three, emitted from one call site — see `references/signals.md`.

## Metrics baseline

**RED for every request-handling surface** — Rate, Errors, Duration. Derived from a single
histogram (`http.server.request.duration`) with `http.route`, `http.request.method`,
`http.response.status_code`.

**USE for resources** — Utilisation, Saturation, Errors: connection pool in use vs max,
goroutines, heap, GC pause.

Saturation is the one people skip and then wish they hadn't: a pool at 100% utilisation
with requests queuing looks like "the database got slow" on every other graph.

Full list with naming rules: `references/signals.md`.

## Stack

```
Go service ──OTLP/gRPC──▶ OTel Collector ──▶ Prometheus  (metrics, with exemplars)
     │                          ├──────────▶ Tempo       (traces)
     └──stdout JSON             └──────────▶ Loki        (logs)
                                                 ▼
                                              Grafana
```

The Collector is deliberately in the path even locally: it's where sampling, redaction and
re-routing live, so changing any of them never touches the service. Swapping Grafana for a
SaaS backend is then an exporter block, not a rebuild.

Logs go **both** to stdout (readable via `docker compose logs`, survives a collector
outage) and via OTLP (structured, correlated, queryable). The fan-out handler that does
this is ~30 lines and lives in `references/instrumentation.md`.

Ready-to-use configs for collector, Prometheus, Tempo, Loki and Grafana provisioning —
including the datasource links that make trace↔log↔metric navigation work — are in
`assets/`. Copy them; the correlation wiring is fiddly and already correct there.

## How to add instrumentation

**A new endpoint** — nothing to do. Middleware covers metrics, tracing and log correlation.
Only add a span attribute if there's a dimension worth filtering traces by
(`span.SetAttributes(attribute.String("order.id", id))` — fine on a span, forbidden on a
metric).

**A new usecase method** — one span, named `<domain>.<operation>`:

```go
ctx, span := tracer.Start(ctx, "order.cancel")
defer span.End()
```

**A new query** — nothing, if it goes through the instrumented pgx pool. Check that the
span carries `db.operation` and table, not the full SQL with values.

**A new domain event** — one call to the event helper, which emits counter + span event +
log together, so the three can't drift.

**A new background job / consumer** — this one *is* manual: no middleware wraps it. Start a
root span per unit of work, emit the same RED trio, and link to the originating trace if
the message carries trace context.

## How to debug with it

The path is fixed, and the stack is configured so each arrow is a click:

1. Alert fires (burn rate on the SLO, not a raw threshold).
2. Grafana RED dashboard → find the route and time window.
3. Click an **exemplar** on the latency graph → lands in Tempo on a real slow trace.
4. Read the span tree → the slow span names the layer.
5. From the span, jump to Loki filtered by `trace_id` → the exact log lines for that
   request.

If any of those steps requires copying an id by hand, the wiring is wrong — check the
datasource provisioning in `assets/grafana/`.

`references/runbook.md` walks a real incident through this.

## Anti-patterns

| Smell | Instead |
|---|---|
| `user_id` / `order_id` as a metric label | span attribute or log field |
| Raw path in `http.route` | route template (`r.Pattern`) |
| `log.Printf` in a handler | `logger.From(ctx).Info(...)` with trace context |
| Logging an error *and* returning it up | record once at the boundary that handles it |
| A span per function | spans at layer boundaries; use attributes for detail |
| `time.Since` timings logged as text | a histogram |
| Full SQL with values as a span attribute | statement without literals, plus `db.operation` |
| Sampling at 100% in production | parent-based ratio + tail sampling for errors |
| Alerting on CPU | alert on symptoms: error rate, latency, saturation |
| `/metrics` served on the public port | separate internal port or path guarded at the edge |
| Secrets or PII in span attributes | drop them, or redact in the collector |

## References

- `references/instrumentation.md` — Go code: SDK setup, slog handler, middleware, pgx,
  outbound clients, shutdown
- `references/signals.md` — what to measure, naming, cardinality, domain events, sampling
- `references/stack.md` — collector/Prometheus/Tempo/Loki/Grafana wiring and correlation
- `references/dashboards-alerts.md` — the dashboards worth having, SLO burn-rate alerts
- `references/runbook.md` — alert → trace → log, worked through
- `assets/` — copy-ready configs and a RED dashboard
