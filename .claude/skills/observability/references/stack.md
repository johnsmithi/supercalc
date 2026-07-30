# The stack

```
Go service ──OTLP/gRPC :4317──▶ OTel Collector ──▶ Prometheus  :9090   metrics + exemplars
     │                                │──────────▶ Tempo       :3200   traces
     └── stdout JSON                  └──────────▶ Loki        :3100   logs
                                                       ▼
                                                   Grafana     :3000
```

Working configs are in `assets/`. Copy them rather than rewriting: the parts that make
trace↔log↔metric navigation work are three specific stanzas in the Grafana datasource file,
and getting them subtly wrong yields a stack that looks fine and answers nothing.

## Why the collector is in the path even locally

It costs one container and buys three things that would otherwise be code changes:

- **Sampling policy** — tail sampling needs a component that sees whole traces. The service
  cannot.
- **Redaction** — a PII attribute that slipped through is dropped centrally, immediately,
  without a deploy.
- **Routing** — swapping Grafana for Datadog is an exporter block.

Local and production run the same collector config with different exporters, so a pipeline
change is tested before it ships.

## Collector pipeline

```yaml
receivers:
  otlp:
    protocols:
      grpc: { endpoint: 0.0.0.0:4317 }
      http: { endpoint: 0.0.0.0:4318 }

processors:
  # First in the chain: under memory pressure the collector must shed telemetry
  # rather than OOM and take the whole pipeline down.
  memory_limiter:
    check_interval: 1s
    limit_percentage: 75
    spike_limit_percentage: 20
  batch:
    timeout: 5s
    send_batch_size: 512
  resourcedetection:
    detectors: [env, system]

exporters:
  prometheus:
    endpoint: 0.0.0.0:8889
    enable_open_metrics: true     # required for exemplars to survive the hop
    resource_to_telemetry_conversion: { enabled: true }
  otlp/tempo:
    endpoint: tempo:4317
    tls: { insecure: true }
  otlphttp/loki:
    endpoint: http://loki:3100/otlp
```

Exemplars are the click-through from a latency graph to a real trace. They only survive if
**all three** are true: the SDK records the measurement inside a sampled span, the collector
exports with `enable_open_metrics`, and Prometheus runs with
`--enable-feature=exemplar-storage` and scrapes via OpenMetrics. Miss any one and the graphs
still look right — the little diamonds just never appear.

## Tail sampling (production)

```yaml
processors:
  tail_sampling:
    decision_wait: 10s          # must exceed your p99, or slow traces are judged early
    policies:
      - name: errors
        type: status_code
        status_code: { status_codes: [ERROR] }
      - name: slow
        type: latency
        latency: { threshold_ms: 1000 }
      - name: baseline
        type: probabilistic
        probabilistic: { sampling_percentage: 5 }
```

Keep every error and every slow request, sample the boring remainder. With head sampling
alone at 5%, you keep 5% of your incidents.

`decision_wait` buffers spans in memory — that is the cost, and it is why tail sampling is
enabled in production and not in mock mode.

## Grafana correlation — the part worth copying exactly

Three links turn three databases into one tool:

**Prometheus → Tempo** (exemplar diamond on a graph jumps to the trace):

```yaml
jsonData:
  exemplarTraceIdDestinations:
    - name: trace_id
      datasourceUid: tempo
```

**Tempo → Loki** (from a span, show that request's logs):

```yaml
jsonData:
  tracesToLogsV2:
    datasourceUid: loki
    filterByTraceID: true
    spanStartTimeShift: -5m
    spanEndTimeShift: 5m
```

**Loki → Tempo** (from a log line, open its trace):

```yaml
jsonData:
  derivedFields:
    - name: TraceID
      matcherRegex: '"trace_id":"(\w+)"'
      url: '$${__value.raw}'
      datasourceUid: tempo
```

The `$$` is not a typo — Compose interpolates `$`, so a single `$` would be eaten before
Grafana ever sees the file.

`spanStartTimeShift` matters: without a window around the span, Loki is queried for an
instant and returns nothing, which reads as "no logs for this request".

## Storage in this setup

Tempo and Loki use local filesystem storage with short retention — enough to debug what
just happened, not an archive. Prometheus keeps 15 days.

In production these become object storage (S3/GCS) with the same configs; that is a
storage-block change, not an architecture change. Do not run this compose stack as your
production monitoring: single replica, no replication, no backups.

## Resource cost

Roughly 1.5–2 GB of RAM for the five containers, most of it Loki and Tempo. That is the
price of having them always on in modes 2 and 3 — the trade chosen deliberately, because
telemetry you only turn on during an incident is telemetry you have never tested.

If a laptop struggles, cut Loki first: stdout logs still work via `docker compose logs`.

## Security

- The stack ports are published to localhost only. Nothing here is authenticated.
- Grafana runs with anonymous admin access **locally only** — never with that config
  anywhere reachable.
- `/metrics` and the collector's OTLP ports are never exposed through the edge proxy.
- Redaction processors in the collector are a backstop. The primary control is not putting
  PII in telemetry in the first place — see `references/signals.md`.
