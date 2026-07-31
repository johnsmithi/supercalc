// Package httpapi is the HTTP adapter: routing, middleware, DTO ↔ domain
// mapping and the single place domain errors become status codes.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/supercalc/api/internal/infra/observability"
)

type RouterConfig struct {
	Service    CalcService
	Starter    sessionStarter
	Obs        *observability.HTTP
	Log        *slog.Logger
	Version    string
	InstanceID string
	CORSOrigin string
	Ready      func(context.Context) error
}

func NewRouter(cfg RouterConfig) http.Handler {
	h := NewHandler(cfg.Service, cfg.Log)
	mux := http.NewServeMux()

	// Routes are registered through Instrument so that r.Pattern is already set
	// when the middleware runs — that is what gives a route *template* as the
	// metric label instead of a path full of ids.
	route := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, cfg.Obs.Instrument(fn)) }

	route("POST /api/calc", h.Calc)
	route("GET /api/history", h.History)

	// Probes stay dependency-free and uninstrumented: traffic no user generated
	// must not shape the RED graphs, and liveness must not fail because the
	// database blipped.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"status": "ok", "version": cfg.Version, "instance": cfg.InstanceID,
		})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if cfg.Ready != nil {
			if err := cfg.Ready(r.Context()); err != nil {
				// Readiness failing takes the instance out of the load
				// balancer; liveness failing restarts it. Different questions,
				// different endpoints.
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{
					"status": "unavailable", "reason": err.Error(),
				})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})

	handler := Chain(mux,
		RequestID,
		ServedBy(cfg.InstanceID),
		CORS(cfg.CORSOrigin),
		Recovery(cfg.Log),
		Session(cfg.Starter, cfg.Log),
	)

	// otelhttp outermost: the span must exist before anything else runs, so
	// every log line inside can carry its trace_id.
	return otelhttp.NewHandler(handler, "http.server",
		otelhttp.WithFilter(func(r *http.Request) bool {
			return r.URL.Path != "/healthz" && r.URL.Path != "/readyz"
		}),
	)
}
