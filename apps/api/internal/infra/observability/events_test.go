package observability_test

import (
	"context"
	"log/slog"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/supercalc/api/internal/domain"
	"github.com/supercalc/api/internal/infra/observability"
)

// collect returns the domain-event counter's data points.
//
// A manual reader instead of a live collector: this asks what the SDK actually
// recorded, which is the question a dashboard showing a stuck number raises.
func collect(t *testing.T, emit func(*observability.Events)) []metricdata.DataPoint[int64] {
	t.Helper()

	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })

	events, err := observability.NewEvents(provider.Meter("test"), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("NewEvents: %v", err)
	}
	emit(events)

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	for _, scope := range rm.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name != "supercalc.domain.events" {
				continue
			}
			sum, ok := m.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatalf("metric data = %T, want Sum[int64]", m.Data)
			}
			if !sum.IsMonotonic {
				t.Error("counter is not monotonic — increase() would misread it")
			}
			return sum.DataPoints
		}
	}
	t.Fatal("supercalc.domain.events was never recorded")
	return nil
}

func pointFor(t *testing.T, points []metricdata.DataPoint[int64], eventName string) int64 {
	t.Helper()
	for _, p := range points {
		if v, ok := p.Attributes.Value(attribute.Key("event.name")); ok && v.AsString() == eventName {
			return p.Value
		}
	}
	t.Fatalf("no data point for event.name=%q; got %d point(s)", eventName, len(points))
	return 0
}

// Every Emit has to move the counter. A dashboard stuck on a constant means
// either the panel or this — and this is the half that can be checked exactly.
func TestEvents_CountsEveryEmit(t *testing.T) {
	ctx := context.Background()

	points := collect(t, func(e *observability.Events) {
		for range 7 {
			e.Emit(ctx, domain.EventCalculationCreated, attribute.String("calculation.id", "c1"))
		}
		for range 3 {
			e.Emit(ctx, domain.EventSessionStarted, attribute.String("session.id", "s1"))
		}
	})

	if got := pointFor(t, points, domain.EventCalculationCreated); got != 7 {
		t.Errorf("calculation.created = %d, want 7", got)
	}
	if got := pointFor(t, points, domain.EventSessionStarted); got != 3 {
		t.Errorf("session.started = %d, want 3", got)
	}
}

// The free-form attributes are what make a dashboard unusable if they reach the
// metric: one series per calculation id instead of one per event name.
func TestEvents_KeepsIdentifiersOffTheCounter(t *testing.T) {
	ctx := context.Background()

	points := collect(t, func(e *observability.Events) {
		for _, id := range []string{"a", "b", "c", "d"} {
			e.Emit(ctx, domain.EventCalculationCreated, attribute.String("calculation.id", id))
		}
	})

	if len(points) != 1 {
		t.Fatalf("%d series for one event name — an identifier leaked into the labels", len(points))
	}
	if points[0].Attributes.Len() != 1 {
		t.Errorf("attributes = %v, want only event.name", points[0].Attributes.ToSlice())
	}
	if got := pointFor(t, points, domain.EventCalculationCreated); got != 4 {
		t.Errorf("value = %d, want 4", got)
	}
}
