# What to measure

## Choosing a signal

| You need to answer | Use | Cost per unique value |
|---|---|---|
| Is it broken, how badly, since when | **metric** | high — every label combination is a stored time series forever |
| Why was *this* request slow | **trace** | low — sampled, and attributes are free-form |
| What exactly happened, in order | **log** | low — indexed by labels, searched by content |

This table is the cardinality rule in disguise: identifiers go on traces and logs, never on
metrics. `order_id` as a metric label with 100k orders is 100k series; as a span attribute
it costs nothing and is *more* useful, because you can filter traces by it.

## RED — for anything serving requests

One histogram gives all three:

```
http.server.request.duration{http.route, http.request.method, http.response.status_code}
```

- **Rate** — `sum(rate(...count[5m])) by (http_route)`
- **Errors** — same, filtered to `status_code =~ "5.."`
- **Duration** — `histogram_quantile(0.99, ...)`

Label budget: route × method × status. With 20 routes that's a few hundred series — fine.
Add `user_id` and it is a few hundred thousand. Add `order_id` and Prometheus dies.

Apply RED to every request-handling surface, not just HTTP: queue consumers, cron jobs,
gRPC handlers. A background job with no error-rate metric fails silently for weeks.

## USE — for resources

Utilisation, Saturation, Errors. The saturation ones are the ones people skip:

| Resource | Metrics |
|---|---|
| DB pool | connections in use, max, **acquires that had to wait** |
| Goroutines | count (a steady climb is a leak) |
| Heap | allocated, GC pause, GC frequency |
| Outbound HTTP | in-flight requests, timeouts |

`db.client.connections.wait_count` climbing while query latency looks normal is the
signature of pool exhaustion, and it is invisible on every other graph — the requests are
queuing before they ever reach the database.

## Naming

Follow OpenTelemetry semantic conventions. They look verbose next to `api_latency_ms`, but
dashboards, alert libraries and vendor integrations are all keyed to them, and a
non-standard name means writing every one of those yourself.

- Dotted namespaces: `http.server.request.duration`, `db.client.operation.duration`
- Base units, no suffix in the name: seconds and bytes, not `_ms` or `_kb`
- Domain metrics get a product prefix: `supercalc.order.cancelled`
- Counters name the thing counted, not the act: `supercalc.order.cancelled`, not
  `supercalc_cancel_calls_total`

The Prometheus exporter converts dots to underscores and appends `_total`/`_seconds` — so
`http.server.request.duration` is queried as `http_server_request_duration_seconds`. Write
OTel names in code, Prometheus names in queries.

## Attribute rules

**Allowed on metrics** — closed sets known at deploy time: route template, method, status
code, operation name, queue name, error *category*.

**Forbidden on metrics** — anything unbounded: user/order/session id, email, raw path or
URL, error message or stack, SQL text, free-form input, timestamps.

**Encouraged on spans** — exactly those forbidden values. That is what spans are for.

When you need "errors by reason", map to a small closed enum (`timeout`, `conflict`,
`validation`, `upstream`, `internal`) rather than using the error string.

## Domain events

The user-visible business facts: `order.created`, `order.cancelled`, `payment.failed`.
Three destinations, and the choice is not arbitrary:

| Destination | When | Why |
|---|---|---|
| **Counter** | the business would notice it stopping | so it can be graphed and alerted on |
| **Span event** | it explains a request's behavior | appears in the trace at the right moment |
| **Log line** | someone will search for it by id | greppable, carries full context |

Most events deserve all three, which is why they should be emitted from one call site —
otherwise the counter gets added and the log line drifts away over the next six months.

```go
// internal/infra/observability/events.go
type Events struct {
	counter metric.Int64Counter
	log     *slog.Logger
}

// Emit records one domain event as counter + span event + log line.
//
// name MUST come from a closed set of constants — it becomes a metric attribute,
// so a generated or user-derived name is a cardinality leak.
func (e *Events) Emit(ctx context.Context, name string, attrs ...attribute.KeyValue) {
	e.counter.Add(ctx, 1, metric.WithAttributes(attribute.String("event.name", name)))

	span := trace.SpanFromContext(ctx)
	span.AddEvent(name, trace.WithAttributes(attrs...))

	e.log.InfoContext(ctx, "domain event",
		append([]any{slog.String("event", name)}, attrsToArgs(attrs)...)...)
}
```

```go
// internal/domain/events.go — the closed set, in the domain, next to the rules
const (
	EventOrderCreated   = "order.created"
	EventOrderCancelled = "order.cancelled"
	EventPaymentFailed  = "payment.failed"
)
```

Only `event.name` goes to the counter; the identifiers ride along on the span and the log.

## Sampling

| Environment | Setting |
|---|---|
| mock / local | `SampleRatio = 1.0` — traces are the point of running locally |
| staging | 1.0, or 0.5 under load testing |
| production | 0.05–0.1 head sampling, **plus tail sampling for errors and slow requests** |

Head sampling alone throws away the traces you most want: errors are rare, so a 5% ratio
keeps 5% of them. Tail sampling in the collector sees the finished trace and can keep
100% of errors and slow requests while dropping most successful fast ones. The policy lives
in `otel-collector.yaml`; see `references/stack.md`.

Always `ParentBased`. A child service making its own sampling decision produces traces with
holes, which look like the missing service is the bottleneck.

## What not to emit

- **A metric per endpoint hand-written.** The middleware covers it. Hand-rolled duplicates
  drift from the standard one and disagree during an incident.
- **Debug logs in the hot path at info level.** They cost money in Loki and hide the signal.
- **A span per function.** Spans are for boundaries; use attributes and events for detail.
  A 400-span trace is unreadable.
- **`/metrics` publicly.** Serve it on the internal port, or block `/metrics` at the edge.
- **PII anywhere.** If it can't be in a support ticket, it can't be in telemetry. Redact in
  the collector as a backstop, not as the primary control.
