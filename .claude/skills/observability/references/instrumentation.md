# Instrumenting a Go service

Everything lives in `internal/infra/observability/`. It is infrastructure: `domain` and
`usecase` must never import it, except for the tracer/meter handles they receive.

## Dependencies

```bash
go get go.opentelemetry.io/otel \
       go.opentelemetry.io/otel/sdk \
       go.opentelemetry.io/otel/sdk/metric \
       go.opentelemetry.io/otel/sdk/log \
       go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc \
       go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc \
       go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc \
       go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp \
       go.opentelemetry.io/contrib/instrumentation/runtime \
       go.opentelemetry.io/contrib/bridges/otelslog \
       github.com/exaring/otelpgx
```

## SDK setup

```go
// internal/infra/observability/otel.go
package observability

type Config struct {
	ServiceName  string
	Version      string
	Environment  string
	OTLPEndpoint string  // empty disables export entirely
	SampleRatio  float64
}

// Setup wires traces, metrics and logs. The returned shutdown must run before the
// process exits, or the last batch of telemetry is lost — which is exactly the
// batch describing the crash you are investigating.
func Setup(ctx context.Context, cfg Config) (*Providers, func(context.Context) error, error) {
	if cfg.OTLPEndpoint == "" {
		return noopProviders(), func(context.Context) error { return nil }, nil
	}

	res, err := resource.New(ctx,
		resource.WithFromEnv(),        // OTEL_RESOURCE_ATTRIBUTES
		resource.WithTelemetrySDK(),
		resource.WithHost(),
		resource.WithAttributes(
			semconv.ServiceName(cfg.ServiceName),
			semconv.ServiceVersion(cfg.Version),
			semconv.DeploymentEnvironmentName(cfg.Environment),
		),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("otel resource: %w", err)
	}

	var shutdowns []func(context.Context) error

	// ---- traces ----
	traceExp, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(cfg.OTLPEndpoint),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("otlp trace exporter: %w", err)
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		sdktrace.WithBatcher(traceExp),
		// ParentBased keeps a trace whole: once the edge decided to sample a
		// request, every downstream service honours that decision. A bare
		// ratio sampler would produce traces with holes in them.
		sdktrace.WithSampler(sdktrace.ParentBased(
			sdktrace.TraceIDRatioBased(cfg.SampleRatio),
		)),
	)
	otel.SetTracerProvider(tp)
	shutdowns = append(shutdowns, tp.Shutdown)

	// W3C tracecontext + baggage, so context crosses process boundaries.
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{},
	))

	// ---- metrics ----
	metricExp, err := otlpmetricgrpc.New(ctx,
		otlpmetricgrpc.WithEndpoint(cfg.OTLPEndpoint),
		otlpmetricgrpc.WithInsecure(),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("otlp metric exporter: %w", err)
	}
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExp,
			sdkmetric.WithInterval(15*time.Second))),
	)
	otel.SetMeterProvider(mp)
	shutdowns = append(shutdowns, mp.Shutdown)

	// Go runtime metrics: heap, goroutines, GC. Free saturation signal.
	if err := runtimeinst.Start(runtimeinst.WithMeterProvider(mp)); err != nil {
		return nil, nil, fmt.Errorf("runtime metrics: %w", err)
	}

	// ---- logs ----
	logExp, err := otlploggrpc.New(ctx,
		otlploggrpc.WithEndpoint(cfg.OTLPEndpoint),
		otlploggrpc.WithInsecure(),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("otlp log exporter: %w", err)
	}
	lp := sdklog.NewLoggerProvider(
		sdklog.WithResource(res),
		sdklog.WithProcessor(sdklog.NewBatchProcessor(logExp)),
	)
	shutdowns = append(shutdowns, lp.Shutdown)

	// Export failures must never surface as application errors.
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		slog.Warn("otel export failed", "err", err)
	}))

	return &Providers{Tracer: tp.Tracer(cfg.ServiceName), Meter: mp.Meter(cfg.ServiceName), Logs: lp},
		func(ctx context.Context) error {
			var errs []error
			for _, fn := range shutdowns {
				errs = append(errs, fn(ctx))
			}
			return errors.Join(errs...)
		}, nil
}
```

`OTLPEndpoint == ""` returning no-op providers is what keeps the mocked run mode runnable
with no collector: instrumentation calls still compile and execute, they just go nowhere.
Guarding every call site with `if tracer != nil` instead would be noise in every file
forever.

**Pin the semconv import to the version the SDK's own `resource.Default()` uses.**
`resource.Merge` refuses to combine resources with different Schema URLs and fails at
startup with `conflicting Schema URL`. After any otel upgrade:

```bash
grep -r 'semconv/v' $(go list -m -f '{{.Dir}}' go.opentelemetry.io/otel/sdk)/resource
```

Cover it with a test that calls `Setup` with a non-empty endpoint — the exporters connect
lazily, so no collector is needed. Without one, every test passes on the no-op path while
the real startup path is broken, and the failure surfaces in a container instead.

## Logging: stdout *and* OTLP, with trace context

```go
// internal/infra/observability/logger.go

// traceHandler stamps trace_id/span_id onto every record that has a span in ctx.
type traceHandler struct{ slog.Handler }

func (h traceHandler) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r.AddAttrs(
			slog.String("trace_id", sc.TraceID().String()),
			slog.String("span_id", sc.SpanID().String()),
		)
	}
	return h.Handler.Handle(ctx, r)
}

// These two are easy to forget, and forgetting them silently drops every attribute
// added via logger.With(...) — a bug that only shows up in production logs.
func (h traceHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return traceHandler{h.Handler.WithAttrs(as)}
}
func (h traceHandler) WithGroup(name string) slog.Handler {
	return traceHandler{h.Handler.WithGroup(name)}
}

// fanout writes each record to several handlers.
type fanout struct{ handlers []slog.Handler }

func (f fanout) Enabled(ctx context.Context, l slog.Level) bool {
	for _, h := range f.handlers {
		if h.Enabled(ctx, l) {
			return true
		}
	}
	return false
}

func (f fanout) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, h := range f.handlers {
		if h.Enabled(ctx, r.Level) {
			errs = append(errs, h.Handle(ctx, r.Clone()))
		}
	}
	return errors.Join(errs...)
}

func (f fanout) WithAttrs(as []slog.Attr) slog.Handler {
	out := make([]slog.Handler, len(f.handlers))
	for i, h := range f.handlers {
		out[i] = h.WithAttrs(as)
	}
	return fanout{out}
}

func (f fanout) WithGroup(name string) slog.Handler {
	out := make([]slog.Handler, len(f.handlers))
	for i, h := range f.handlers {
		out[i] = h.WithGroup(name)
	}
	return fanout{out}
}

func NewLogger(level slog.Level, lp *sdklog.LoggerProvider, serviceName string) *slog.Logger {
	handlers := []slog.Handler{
		slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}),
	}
	if lp != nil {
		handlers = append(handlers, otelslog.NewHandler(serviceName,
			otelslog.WithLoggerProvider(lp)))
	}
	return slog.New(traceHandler{fanout{handlers}})
}
```

Two destinations on purpose: stdout keeps `docker compose logs` and post-mortem forensics
working when the collector is down, OTLP gives structured, queryable, trace-linked logs.
Picking only one always costs you the other exactly when you need it.

`r.Clone()` matters — `slog.Record` shares its attribute backing array, so handing the same
record to two handlers without cloning can corrupt attributes.

## HTTP middleware

Registration wraps each route, so `r.Pattern` (Go 1.23+) is already set when the middleware
runs. That gives a **route template** label for free — the single most important thing
standing between you and a cardinality explosion.

```go
// internal/adapter/http/router.go
func NewRouter(svc *order.Service, obs *observability.HTTP, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()

	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, obs.Instrument(fn)) }

	h("GET /api/orders", oh.List)
	h("GET /api/orders/{id}", oh.Get)
	h("POST /api/orders/{id}/cancel", oh.Cancel)

	// Not instrumented: probes must stay dependency-free and must not pollute
	// RED metrics with traffic no user generated.
	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("GET /readyz", ready)

	return otelhttp.NewHandler(
		middleware.Chain(mux, middleware.RequestID, middleware.Recovery(log)),
		"http.server",
		otelhttp.WithFilter(func(r *http.Request) bool {
			return r.URL.Path != "/healthz" && r.URL.Path != "/readyz" && r.URL.Path != "/metrics"
		}),
	)
}
```

```go
// internal/infra/observability/http.go
type HTTP struct {
	duration metric.Float64Histogram
	inflight metric.Int64UpDownCounter
}

func NewHTTP(m metric.Meter) (*HTTP, error) {
	dur, err := m.Float64Histogram("http.server.request.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duration of inbound HTTP requests."),
		metric.WithExplicitBucketBoundaries(
			0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10),
	)
	if err != nil {
		return nil, err
	}
	inflight, err := m.Int64UpDownCounter("http.server.active_requests")
	if err != nil {
		return nil, err
	}
	return &HTTP{duration: dur, inflight: inflight}, nil
}

func (o *HTTP) Instrument(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		route := r.Pattern // set by ServeMux before the handler runs
		ctx := r.Context()

		// Name the span after the route, not the raw path, or every id becomes
		// its own operation name in Tempo.
		trace.SpanFromContext(ctx).SetName(r.Method + " " + route)

		base := []attribute.KeyValue{
			semconv.HTTPRequestMethodKey.String(r.Method),
			semconv.HTTPRoute(route),
		}
		o.inflight.Add(ctx, 1, metric.WithAttributes(base...))
		defer o.inflight.Add(ctx, -1, metric.WithAttributes(base...))

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next(rec, r)

		attrs := append(base, semconv.HTTPResponseStatusCode(rec.status))
		o.duration.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(attrs...))

		if rec.status >= 500 {
			span := trace.SpanFromContext(ctx)
			span.SetStatus(codes.Error, http.StatusText(rec.status))
		}
	})
}
```

The status recorder must not hide `http.Flusher`, `http.Hijacker` or `io.ReaderFrom` from
the handler — a naive wrapper silently breaks streaming and websockets. Either implement
the pass-throughs or use `github.com/felixge/httpsnoop`, which exists for this.

Exemplars — the click-through from a latency graph to a real trace — are attached
automatically by the OTel SDK when a measurement is recorded inside a sampled span. That is
why `o.duration.Record(ctx, ...)` must receive the **request context**, not
`context.Background()`.

## Database

```go
cfg, err := pgxpool.ParseConfig(dsn)
if err != nil {
	return nil, fmt.Errorf("parse dsn: %w", err)
}
cfg.ConnConfig.Tracer = otelpgx.NewTracer(
	otelpgx.WithTrimSQLInSpanName(),
	otelpgx.WithDisableQuerySpanNamePrefix(),
)
pool, err := pgxpool.NewWithConfig(ctx, cfg)
```

Pool saturation as observable gauges — the metric that explains most "the database is slow"
incidents, because it shows the queue rather than the symptom:

```go
func RegisterPoolMetrics(m metric.Meter, pool *pgxpool.Pool) error {
	acquired, _ := m.Int64ObservableGauge("db.client.connections.usage",
		metric.WithDescription("Connections currently in use."))
	maxConns, _ := m.Int64ObservableGauge("db.client.connections.max")
	waitCount, _ := m.Int64ObservableCounter("db.client.connections.wait_count",
		metric.WithDescription("Acquires that had to wait for a free connection."))

	_, err := m.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s := pool.Stat()
		o.ObserveInt64(acquired, int64(s.AcquiredConns()))
		o.ObserveInt64(maxConns, int64(s.MaxConns()))
		o.ObserveInt64(waitCount, s.EmptyAcquireCount())
		return nil
	}, acquired, maxConns, waitCount)
	return err
}
```

Never put the SQL statement's literal values in a span attribute: they contain user data,
and they turn every query into a distinct string in the trace backend.

## Outbound HTTP

```go
client := &http.Client{
	Timeout:   10 * time.Second,
	Transport: otelhttp.NewTransport(http.DefaultTransport),
}
```

That single line propagates `traceparent` downstream, so a slow dependency shows up as a
child span rather than as unexplained gap time.

## Usecase spans and domain events

```go
func (s *Service) Cancel(ctx context.Context, id string) (*domain.Order, error) {
	ctx, span := s.tracer.Start(ctx, "order.cancel")
	defer span.End()
	span.SetAttributes(attribute.String("order.id", id)) // fine here, never on a metric

	o, err := s.repo.ByID(ctx, id)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "load order")
		return nil, err
	}
	if err := o.Cancel(); err != nil {
		span.RecordError(err)
		return nil, err
	}
	if err := s.repo.Save(ctx, o); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "save order")
		return nil, err
	}

	s.events.Emit(ctx, "order.cancelled", attribute.String("order.id", o.ID))
	return o, nil
}
```

`Emit` writes the counter, the span event and the log line from one place — see
`references/signals.md` for the helper and the rules about which events deserve which.

## Wiring in main

```go
obs, shutdownObs, err := observability.Setup(ctx, observability.Config{
	ServiceName:  "supercalc-api",
	Version:      version,
	Environment:  string(cfg.AppMode),
	OTLPEndpoint: cfg.OTLPEndpoint,
	SampleRatio:  cfg.TraceSampleRatio,
})
if err != nil {
	return err
}
defer func() {
	// Its own context: the request context is already cancelled during shutdown,
	// and flushing the final batch needs a live one.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := shutdownObs(ctx); err != nil {
		slog.Warn("otel shutdown", "err", err)
	}
}()

log := observability.NewLogger(cfg.LogLevel, obs.Logs, "supercalc-api")
slog.SetDefault(log)
```

## Testing

Assert on telemetry the same way you assert on behavior, using the in-memory exporters:

```go
rec := tracetest.NewSpanRecorder()
tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))

// ... exercise the usecase ...

spans := rec.Ended()
if got := spans[0].Name(); got != "order.cancel" {
	t.Errorf("span name = %q, want order.cancel", got)
}
```

Worth doing for the handful of spans and metrics that alerts depend on. An alert wired to a
metric nobody emits any more is worse than no alert.
