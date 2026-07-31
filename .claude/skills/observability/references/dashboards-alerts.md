# Dashboards and alerts

## The dashboards worth having

Three, and no more until something is actually missing. A wall of forty panels is browsed,
not read.

**1. Service RED** (`assets/grafana/dashboards/api-red.json`) — the one opened during an
incident:

- request rate by route
- error rate (5xx) by route, as a percentage
- p50 / p95 / p99 latency, with exemplars enabled
- in-flight requests
- a table of the slowest routes

**2. Resources (USE)** — the "why" behind the RED graphs:

- DB pool: in use vs max, **wait count**
- goroutines, heap, GC pause
- outbound client latency and timeouts
- container CPU/memory

**3. Business** — one panel per domain event counter. Orders created, cancelled, payments
failed. This is the dashboard that catches the deploy which broke nothing technically and
stopped all sales: RED is green, business is flat.

Dashboards are provisioned from files, not edited in the UI. A dashboard that exists only
in Grafana's database disappears with the volume and can't be reviewed in a pull request.

## Useful queries

Metric names below are the Prometheus form — OTel's `http.server.request.duration` becomes
`http_server_request_duration_seconds`.

```promql
# request rate per route
sum by (http_route) (rate(http_server_request_duration_seconds_count[5m]))

# error ratio per route
sum by (http_route) (rate(http_server_request_duration_seconds_count{http_response_status_code=~"5.."}[5m]))
/
sum by (http_route) (rate(http_server_request_duration_seconds_count[5m]))

# p99 latency per route
histogram_quantile(0.99,
  sum by (le, http_route) (rate(http_server_request_duration_seconds_bucket[5m])))

# pool saturation — requests queuing for a connection
rate(db_client_connections_wait_count_total[5m])

# a business event flatlining
sum(rate(supercalc_domain_events_total{event_name="order.created"}[15m]))
```

## Alert on symptoms, not causes

High CPU is not an incident; a slow checkout is. Alerting on causes produces pages nobody
can act on and trains people to ignore the channel.

Alert on: error rate, latency, saturation, and business events stopping. Not on: CPU,
memory, goroutine count — those belong on dashboards, as the explanation you reach for
*after* a symptom alert fires.

## SLO burn-rate alerts

A fixed threshold ("error rate > 1%") fires on a five-second blip at 3 a.m. and stays quiet
through a slow bleed that eats the month's budget. Burn rate fixes both by asking: *at this
rate, how fast is the error budget going?*

With a 99.9% availability target, the budget is 0.1% of requests. Two windows:

```yaml
groups:
  - name: slo
    rules:
      # Fast burn: 14.4x budget rate over 1h ⇒ the month's budget gone in ~2 days. Page.
      - alert: ErrorBudgetFastBurn
        expr: |
          (
            sum(rate(http_server_request_duration_seconds_count{http_response_status_code=~"5.."}[1h]))
            /
            sum(rate(http_server_request_duration_seconds_count[1h]))
          ) > (14.4 * 0.001)
        for: 2m
        labels: { severity: page }
        annotations:
          summary: "Burning the error budget 14x faster than sustainable"

      # Slow burn: 6x over 6h ⇒ degradation nobody noticed. Ticket, not a page.
      - alert: ErrorBudgetSlowBurn
        expr: |
          (
            sum(rate(http_server_request_duration_seconds_count{http_response_status_code=~"5.."}[6h]))
            /
            sum(rate(http_server_request_duration_seconds_count[6h]))
          ) > (6 * 0.001)
        for: 15m
        labels: { severity: ticket }
```

The multipliers (14.4 and 6) are the standard Google SRE pair: they make "budget exhausted
in 2 days" and "in 5 days" respectively, for a 30-day window.

## The rest of the alert set

```yaml
      - alert: LatencyP99Degraded
        expr: |
          histogram_quantile(0.99,
            sum by (le, http_route) (rate(http_server_request_duration_seconds_bucket[5m]))) > 2
        for: 10m
        labels: { severity: ticket }

      - alert: DBPoolSaturated
        expr: rate(db_client_connections_wait_count_total[5m]) > 0
        for: 5m
        annotations:
          summary: "Requests are queuing for a database connection"

      - alert: ServiceDown
        expr: up{job="otel-collector"} == 0
        for: 2m
        labels: { severity: page }

      - alert: NoOrdersCreated
        expr: sum(rate(supercalc_domain_events_total{event_name="order.created"}[15m])) == 0
        for: 15m
        annotations:
          summary: "No orders created in 15 minutes — check before assuming it is traffic"
```

## Alert hygiene

- **Every alert has a runbook link.** An alert nobody knows how to action is noise.
- **`for:` on everything.** Without it, one scrape gap pages someone.
- **Two severities.** `page` wakes a human; `ticket` waits for morning. A third tier means
  the first two aren't trusted.
- **Delete alerts that never fire and alerts that always fire.** Both are lying.
- **A new alert is reviewed like code.** It lives in `assets/prometheus/alerts.yml`, in git.
