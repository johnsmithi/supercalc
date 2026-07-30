# Debugging with the stack

The whole setup exists to make one path fast. If any step needs copying an id by hand, the
wiring is broken — check the Grafana datasource provisioning in `assets/grafana/`.

## The path

**1. The alert says what hurts.** `ErrorBudgetFastBurn` — symptom, not cause. Resist
guessing at this point; the next four steps take two minutes.

**2. RED dashboard, narrowed to the alert window.** Which route? All of them, or one? Did
the rate change, or only the error ratio?

- one route → a code path
- every route → a shared dependency (database, an upstream, the pool)
- rate dropped *and* errors rose → something upstream is failing before reaching you

**3. Click an exemplar** on the latency or error graph. The diamond under a spike is a real
request from that moment. This lands in Tempo on that exact trace — no ids typed, no
guessing which request was representative.

**4. Read the span tree.** Where did the time actually go?

| What the trace shows | Usual cause |
|---|---|
| one DB span dominates | missing index, lock contention, a query that grew with the table |
| many small DB spans | N+1 — a loop calling the repository |
| gap between spans | waiting on something uninstrumented: pool acquire, GC, CPU starvation |
| outbound span slow | dependency; check whether its own trace continues |
| span short, total long | time spent before your handler — the edge, or the queue |

**5. Jump to logs from the span.** Tempo's "Logs for this span" opens Loki filtered by
`trace_id`, giving only that request's lines — not everything that happened that second.

**6. Confirm before fixing.** The trace shows one slow request. Go back to the metric and
check whether that shape explains the aggregate. One slow trace can be a coincidence.

## Common shapes

**"The database is slow" but DB spans look normal.** Check
`db_client_connections_wait_count`. If it climbs, requests are queuing for a *connection*,
not waiting on Postgres. The fix is pool size or query duration upstream of it, and no
database metric would have shown it.

**Errors up, latency down.** Something is failing fast — validation, auth, a dependency
refusing connections. Fast failures pull the latency average down, which is why alerting on
average latency alone misses whole classes of incident.

**p99 up, p50 flat.** A subset of requests: one tenant, one big account, a cold cache path.
Filter traces by span attributes (`order.id`, tenant) — the attributes explicitly kept off
metrics are what makes this possible.

**Everything green, business flat.** RED sees HTTP 200s; the business dashboard sees that
nothing is being created. Usually a client-side or contract break — the request succeeds
and does nothing. This is the case the third dashboard exists for.

**No traces at all.** In order: is `OTEL_EXPORTER_OTLP_ENDPOINT` set for the service; is the
collector up (`docker compose logs otel-collector`); is the sample ratio zero; did the
service shut down without flushing.

## When telemetry itself is broken

- **Exemplars missing** — all three conditions must hold: measurement recorded inside a
  sampled span with the request context, collector exporting with `enable_open_metrics`,
  Prometheus started with `--enable-feature=exemplar-storage`. Graphs look fine either way,
  which is why this is worth checking explicitly.
- **Logs without `trace_id`** — the log call used `Info` instead of `InfoContext`, so the
  handler never saw a context. Grep for `\.Info\(` in handlers and usecases.
- **Cardinality explosion** — Prometheus memory climbing, queries slowing. Find it with
  `topk(10, count by (__name__)({__name__=~".+"}))`, then look for the label carrying an id.
- **Traces with holes** — a service in the chain isn't propagating context, or isn't using
  `ParentBased` sampling and made its own decision.

## Load-testing the observability

Before trusting it in an incident, break something on purpose in mode 2:

1. Add an artificial 2-second sleep in one handler → confirm p99 moves, an exemplar appears,
   and the trace shows the sleep.
2. Return a 500 from one route → confirm the error-rate panel and the burn-rate alert fire.
3. Set the pool to 1 connection and send concurrent requests → confirm `wait_count` climbs.
4. Stop the collector → confirm the service keeps serving traffic and stdout logs continue.

Step 4 is the important one. Telemetry that can take the service down is worse than none.
