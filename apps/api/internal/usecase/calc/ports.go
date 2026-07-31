package calc

import (
	"context"

	"go.opentelemetry.io/otel/attribute"

	"github.com/supercalc/api/internal/domain"
)

// Ports are declared here, by the code that calls them — both the
// dependency-inversion rule and plain Go idiom, which is why it costs nothing.
// internal/adapter/postgres and internal/adapter/inmem each implement them.

type Repository interface {
	// TouchSession creates the session on first sight and refreshes last_seen
	// afterwards. Called on every request, so it must be idempotent.
	//
	// It reports whether this call created the row, which is what lets the
	// service emit session.started exactly once per session — a request-counting
	// metric cannot answer "how many people started using this today".
	TouchSession(ctx context.Context, session domain.Session) (created bool, err error)

	SaveCalculation(ctx context.Context, c *domain.Calculation) error

	// History returns the session's calculations, newest first.
	History(ctx context.Context, sessionID string, limit int) ([]domain.Calculation, error)
}

// EventEmitter records a domain event as counter + span event + log line at
// once, so the three cannot drift apart.
//
// This is the one place the usecase layer touches something outside the domain:
// the OpenTelemetry *API* (not the SDK) is designed to be importable anywhere,
// like context. The SDK, exporters and wiring stay in infra.
type EventEmitter interface {
	Emit(ctx context.Context, name string, attrs ...attribute.KeyValue)
}
