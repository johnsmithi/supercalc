package observability

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

// Events emits a domain event to all three signals from one call site. Split
// across three call sites, the counter gets added and the log line drifts away
// over the following six months.
type Events struct {
	counter metric.Int64Counter
	log     *slog.Logger
}

func NewEvents(m metric.Meter, log *slog.Logger) (*Events, error) {
	counter, err := m.Int64Counter("supercalc.domain.events",
		metric.WithDescription("Domain events, by event.name."))
	if err != nil {
		return nil, err
	}
	return &Events{counter: counter, log: log}, nil
}

// Emit records the event as counter + span event + log line.
//
// name must come from the closed set of constants in internal/domain: it becomes
// a metric attribute, so a generated name would be a cardinality leak. The
// free-form attrs go only to the span and the log, where they are free.
func (e *Events) Emit(ctx context.Context, name string, attrs ...attribute.KeyValue) {
	e.counter.Add(ctx, 1, metric.WithAttributes(attribute.String("event.name", name)))

	trace.SpanFromContext(ctx).AddEvent(name, trace.WithAttributes(attrs...))

	args := make([]any, 0, len(attrs)+1)
	args = append(args, slog.String("event", name))
	for _, a := range attrs {
		args = append(args, slog.String(string(a.Key), a.Value.Emit()))
	}
	e.log.InfoContext(ctx, "domain event", args...)
}
