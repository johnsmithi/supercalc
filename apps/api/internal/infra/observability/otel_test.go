package observability_test

import (
	"context"
	"testing"
	"time"

	"github.com/supercalc/api/internal/infra/observability"
)

// Setup with an endpoint set must build the resource successfully.
//
// This exists because of a real startup failure: the SDK's resource.Default()
// declares a Schema URL from one semconv version, ours declared another, and
// resource.Merge refuses to combine them — "conflicting Schema URL". Nothing
// caught it, because every other test runs the no-op path where Setup returns
// before touching resources. An otel upgrade that moves the SDK's semconv
// version should fail here, not in a container at 2 a.m.
//
// No collector is needed: the OTLP exporters connect lazily.
func TestSetup_BuildsResourceWithExportEnabled(t *testing.T) {
	ctx := t.Context()

	providers, shutdown, err := observability.Setup(ctx, observability.Config{
		ServiceName:  "supercalc-api",
		Version:      "test",
		Environment:  "local",
		OTLPEndpoint: "127.0.0.1:4317",
		SampleRatio:  1,
	})
	if err != nil {
		t.Fatalf("Setup with export enabled: %v", err)
	}
	t.Cleanup(func() {
		// Its own context with a deadline: the exporters will try to flush to a
		// collector that is not there, and t.Context() is already cancelled.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = shutdown(ctx)
	})

	if providers.Tracer == nil || providers.Meter == nil {
		t.Fatal("Setup returned nil providers")
	}
	if providers.Logs == nil {
		t.Error("Logs provider is nil, but export is enabled")
	}
}

// The no-op path is what keeps `make backend local` runnable with no collector.
func TestSetup_NoEndpointYieldsNoopProviders(t *testing.T) {
	providers, shutdown, err := observability.Setup(t.Context(), observability.Config{
		ServiceName: "supercalc-api",
	})
	if err != nil {
		t.Fatalf("Setup without endpoint: %v", err)
	}
	t.Cleanup(func() { _ = shutdown(context.Background()) })

	if providers.Tracer == nil || providers.Meter == nil {
		t.Fatal("no-op setup must still return usable providers")
	}
	if providers.Logs != nil {
		t.Error("Logs provider must be nil when export is disabled")
	}

	// Instrumentation calls must be safe on the no-op providers — that is the
	// whole point of not guarding every call site with `if tracer != nil`.
	_, span := providers.Tracer.Start(t.Context(), "smoke")
	span.End()

	if _, err := observability.NewHTTP(providers.Meter); err != nil {
		t.Errorf("NewHTTP on a no-op meter: %v", err)
	}
}
