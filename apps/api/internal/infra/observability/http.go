package observability

import (
	"net/http"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

// HTTP holds the RED instruments. Routes are wrapped at registration, so
// r.Pattern is already set when Instrument runs — which is what gives a route
// *template* as the metric label instead of a path full of ids.
type HTTP struct {
	duration metric.Float64Histogram
	inflight metric.Int64UpDownCounter
}

func NewHTTP(m metric.Meter) (*HTTP, error) {
	duration, err := m.Float64Histogram("http.server.request.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duration of inbound HTTP requests."),
		metric.WithExplicitBucketBoundaries(
			0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10),
	)
	if err != nil {
		return nil, err
	}
	inflight, err := m.Int64UpDownCounter("http.server.active_requests",
		metric.WithDescription("In-flight inbound HTTP requests."))
	if err != nil {
		return nil, err
	}
	return &HTTP{duration: duration, inflight: inflight}, nil
}

func (o *HTTP) Instrument(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ctx := r.Context()

		route := r.Pattern
		if route == "" { // not routed through ServeMux patterns
			route = "unmatched"
		}

		// Name the span after the route, not the raw path, or every id becomes
		// its own operation name in the trace backend.
		trace.SpanFromContext(ctx).SetName(r.Method + " " + route)

		base := []attribute.KeyValue{
			attribute.String("http.request.method", r.Method),
			attribute.String("http.route", route),
		}
		o.inflight.Add(ctx, 1, metric.WithAttributes(base...))
		defer o.inflight.Add(ctx, -1, metric.WithAttributes(base...))

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		attrs := append(base, attribute.Int("http.response.status_code", rec.status))
		// The request context, not Background: that is how the SDK attaches the
		// exemplar linking this measurement to the trace.
		o.duration.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(attrs...))

		if rec.status >= http.StatusInternalServerError {
			trace.SpanFromContext(ctx).SetStatus(codes.Error, http.StatusText(rec.status))
		}
	})
}

// statusRecorder captures the status code for the metric label.
//
// It deliberately implements Flush: a wrapper that hides http.Flusher from the
// handler silently breaks streaming responses. This service has no streaming or
// hijacking endpoints yet; adding one means widening this wrapper (or switching
// to felixge/httpsnoop, which exists for exactly this).
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.wroteHeader {
		return
	}
	s.status = code
	s.wroteHeader = true
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if !s.wroteHeader {
		s.WriteHeader(http.StatusOK)
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
