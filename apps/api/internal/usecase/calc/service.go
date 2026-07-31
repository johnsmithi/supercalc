package calc

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/supercalc/api/internal/domain"
)

const (
	defaultHistoryLimit = 20
	maxHistoryLimit     = 100
)

type Service struct {
	repo   Repository
	events EventEmitter
	tracer trace.Tracer
	log    *slog.Logger

	// newID is a field rather than a port: it has exactly one production
	// implementation, and an interface for it would be indirection with no
	// second caller. Tests override it when they need deterministic ids.
	newID func() string
}

func NewService(repo Repository, events EventEmitter, tracer trace.Tracer, log *slog.Logger) *Service {
	return &Service{
		repo:   repo,
		events: events,
		tracer: tracer,
		log:    log,
		newID:  uuid.NewString,
	}
}

// StartSession records that a session made a request. Called from the session
// middleware on every request, which is what makes the page load itself a
// telemetry event: opening the app is enough to know someone is here.
func (s *Service) StartSession(ctx context.Context, session domain.Session) error {
	ctx, span := s.tracer.Start(ctx, "session.touch")
	defer span.End()
	span.SetAttributes(attribute.String("session.id", session.ID))

	created, err := s.repo.TouchSession(ctx, session)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "touch session")
		return fmt.Errorf("touch session: %w", err)
	}

	if created {
		s.events.Emit(ctx, domain.EventSessionStarted, attribute.String("session.id", session.ID))
	}
	return nil
}

func (s *Service) Calculate(ctx context.Context, sessionID, expression string) (*domain.Calculation, error) {
	ctx, span := s.tracer.Start(ctx, "calc.evaluate")
	defer span.End()
	// Fine on a span, forbidden on a metric: the expression is unbounded input.
	span.SetAttributes(
		attribute.String("session.id", sessionID),
		attribute.String("calc.expression", expression),
	)

	c, err := domain.NewCalculation(s.newID(), sessionID, expression)
	if err != nil {
		span.RecordError(err)
		// A rejected expression is the client's problem, not a service fault:
		// leaving span status unset keeps it out of the error-rate SLO.
		return nil, err
	}
	span.SetAttributes(attribute.Float64("calc.result", c.Result))

	if err := s.repo.SaveCalculation(ctx, c); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "save calculation")
		return nil, fmt.Errorf("save calculation: %w", err)
	}

	s.events.Emit(ctx, domain.EventCalculationCreated,
		attribute.String("session.id", sessionID),
		attribute.String("calculation.id", c.ID),
	)
	return c, nil
}

func (s *Service) History(ctx context.Context, sessionID string, limit int) ([]domain.Calculation, error) {
	ctx, span := s.tracer.Start(ctx, "calc.history")
	defer span.End()

	switch {
	case limit <= 0:
		limit = defaultHistoryLimit
	case limit > maxHistoryLimit:
		limit = maxHistoryLimit
	}
	span.SetAttributes(
		attribute.String("session.id", sessionID),
		attribute.Int("history.limit", limit),
	)

	items, err := s.repo.History(ctx, sessionID, limit)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "load history")
		return nil, fmt.Errorf("load history: %w", err)
	}
	span.SetAttributes(attribute.Int("history.count", len(items)))
	return items, nil
}
