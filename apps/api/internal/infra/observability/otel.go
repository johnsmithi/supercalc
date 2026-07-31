// Package observability wires OpenTelemetry: traces, metrics and logs over
// OTLP, plus the helpers that make instrumentation automatic at the boundaries.
package observability

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	// Must match the semconv version the SDK's own resource.Default() declares:
	// resource.Merge refuses to combine two resources with different Schema URLs,
	// and fails at startup with "conflicting Schema URL". Check with
	//   grep -r 'semconv/v' $(go list -m -f '{{.Dir}}' go.opentelemetry.io/otel/sdk)/resource
	// after any otel upgrade.
	semconv "go.opentelemetry.io/otel/semconv/v1.41.0"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

type Config struct {
	ServiceName  string
	InstanceID   string
	Version      string
	Environment  string
	OTLPEndpoint string // empty disables export entirely
	SampleRatio  float64
}

type Providers struct {
	Tracer trace.Tracer
	Meter  metric.Meter
	Logs   *sdklog.LoggerProvider // nil when export is disabled
}

// Setup wires the three signals and returns a shutdown func.
//
// An empty OTLPEndpoint yields no-op providers instead of an error: that is what
// lets mock mode run with no collector while every instrumentation call still
// compiles and executes. Guarding each call site with `if tracer != nil` would
// be noise in every file forever.
func Setup(ctx context.Context, cfg Config) (*Providers, func(context.Context) error, error) {
	noopShutdown := func(context.Context) error { return nil }

	if cfg.OTLPEndpoint == "" {
		return &Providers{
			Tracer: noop.NewTracerProvider().Tracer(cfg.ServiceName),
			Meter:  otel.GetMeterProvider().Meter(cfg.ServiceName), // global default is a no-op
		}, noopShutdown, nil
	}

	res, err := resource.Merge(resource.Default(), resource.NewWithAttributes(
		semconv.SchemaURL,
		semconv.ServiceName(cfg.ServiceName),
		semconv.ServiceVersion(cfg.Version),
		// Distinguishes replicas behind the load balancer. Bounded by the
		// replica count, so it is safe as a metric label — unlike the ids the
		// cardinality rules keep off metrics.
		semconv.ServiceInstanceID(cfg.InstanceID),
		attribute.String("deployment.environment.name", cfg.Environment),
	))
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
		// request, everything downstream honours that decision. A bare ratio
		// sampler produces traces with holes in them.
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(cfg.SampleRatio))),
	)
	otel.SetTracerProvider(tp)
	shutdowns = append(shutdowns, tp.Shutdown)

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

	// Go runtime metrics: heap, goroutines, GC. A free saturation signal.
	if err := runtime.Start(runtime.WithMeterProvider(mp)); err != nil {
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

	providers := &Providers{
		Tracer: tp.Tracer(cfg.ServiceName),
		Meter:  mp.Meter(cfg.ServiceName),
		Logs:   lp,
	}

	return providers, func(ctx context.Context) error {
		var errs []error
		for _, fn := range shutdowns {
			errs = append(errs, fn(ctx))
		}
		return errors.Join(errs...)
	}, nil
}
