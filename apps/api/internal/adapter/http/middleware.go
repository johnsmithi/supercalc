package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"

	"github.com/supercalc/api/internal/domain"
)

// SessionHeader carries the session id in both directions: the browser sends the
// one it has in localStorage, and the server echoes back the one in force —
// which is how a browser with no id yet learns the one the server minted.
const SessionHeader = "X-Session-ID"

type ctxKeySession struct{}

func SessionFrom(ctx context.Context) string {
	id, _ := ctx.Value(ctxKeySession{}).(string)
	return id
}

func Chain(h http.Handler, mw ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mw) - 1; i >= 0; i-- {
		h = mw[i](h)
	}
	return h
}

// Session resolves the session id, records it on the span, and persists it.
//
// Assignment is symmetric on purpose: whichever side sees the request first
// creates the id. The browser normally supplies one from localStorage; if it is
// absent or malformed the server mints one and returns it in the response
// header, and the browser stores that.
//
// The id is an opaque grouping key, never authentication — a client can send any
// UUID and read that session's history. Real identity needs auth on top.
func Session(starter sessionStarter, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get(SessionHeader)
			if _, err := uuid.Parse(id); err != nil {
				id = uuid.NewString()
			}

			// Set before the handler writes anything: headers added after
			// WriteHeader are silently dropped.
			w.Header().Set(SessionHeader, id)

			ctx := context.WithValue(r.Context(), ctxKeySession{}, id)
			trace.SpanFromContext(ctx).SetAttributes(sessionAttr(id))

			// Persisting on every request is what makes opening the page a
			// recorded event: no explicit "start session" call is needed.
			if err := starter.StartSession(ctx, domain.Session{
				ID:        id,
				UserAgent: r.UserAgent(),
			}); err != nil {
				// Degrade rather than fail: an unrecorded session is worth less
				// than a served request.
				log.WarnContext(ctx, "could not persist session", "err", err)
			}

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

type sessionStarter interface {
	StartSession(ctx context.Context, s domain.Session) error
}

// RequestID reuses the edge's X-Request-ID when present, so one identifier spans
// nginx, the service and the logs.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" {
			id = uuid.NewString()
			r.Header.Set("X-Request-ID", id)
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r)
	})
}

// Recovery turns a panic into a 500 plus a logged stack, instead of a dropped
// connection with no trace of why.
func Recovery(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					log.ErrorContext(r.Context(), "panic in handler",
						"panic", rec, "stack", string(debug.Stack()))
					writeError(w, r, errInternal, log)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// CORS is only needed when the browser reaches the API on a different origin —
// Vite running on the host and pointed straight at :8080. Behind the Vite proxy
// or the nginx edge both sides share an origin and this stays disabled.
func CORS(origin string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if origin == "" {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, "+SessionHeader)
			w.Header().Set("Access-Control-Expose-Headers", SessionHeader+", X-Request-ID")
			w.Header().Set("Vary", "Origin")

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ServedByHeader names the replica that handled the request.
const ServedByHeader = "X-Served-By"

// ServedBy stamps the replica id on every response.
//
// Without it, load balancing is invisible: the edge spreads requests across
// replicas and every answer looks identical, so there is no way to tell whether
// balancing works — or which instance produced a bad one.
func ServedBy(instanceID string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(ServedByHeader, instanceID)
			next.ServeHTTP(w, r)
		})
	}
}
