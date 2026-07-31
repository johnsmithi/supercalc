package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"go.opentelemetry.io/otel/attribute"

	"github.com/supercalc/api/internal/domain"
)

const maxBodyBytes = 1 << 20 // 1 MiB

func sessionAttr(id string) attribute.KeyValue {
	return attribute.String("session.id", id)
}

// CalcService is the port the handlers need, declared here next to the caller.
// internal/usecase/calc.Service satisfies it.
type CalcService interface {
	Calculate(ctx context.Context, sessionID, expression string) (*domain.Calculation, error)
	History(ctx context.Context, sessionID string, limit int) ([]domain.Calculation, error)
}

type Handler struct {
	svc CalcService
	log *slog.Logger
}

func NewHandler(svc CalcService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Calc handles POST /api/calc.
func (h *Handler) Calc(w http.ResponseWriter, r *http.Request) {
	req, err := decode[CalcRequest](r)
	if err != nil {
		writeError(w, r, err, h.log)
		return
	}

	c, err := h.svc.Calculate(r.Context(), SessionFrom(r.Context()), req.Expression)
	if err != nil {
		writeError(w, r, err, h.log)
		return
	}
	writeJSON(w, http.StatusCreated, toCalculationResponse(*c))
}

// History handles GET /api/history. The frontend calls it on page load, so
// simply opening the app produces a trace, a metric and a session row.
func (h *Handler) History(w http.ResponseWriter, r *http.Request) {
	sessionID := SessionFrom(r.Context())

	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, r, fmt.Errorf("%w: %w", domain.ErrInvalid,
				FieldError{"limit", "must be an integer"}), h.log)
			return
		}
		limit = parsed
	}

	items, err := h.svc.History(r.Context(), sessionID, limit)
	if err != nil {
		writeError(w, r, err, h.log)
		return
	}
	writeJSON(w, http.StatusOK, toHistoryResponse(sessionID, items))
}

// decode reads and validates a request body.
//
// MaxBytesReader caps the body so a large upload cannot exhaust memory;
// DisallowUnknownFields turns a client's typo into a 400 instead of a silently
// ignored field. The generic constraint means a DTO without Validate() will not
// compile here.
func decode[T interface{ Validate() error }](r *http.Request) (T, error) {
	var v T

	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&v); err != nil {
		return v, fmt.Errorf("%w: malformed JSON body", domain.ErrInvalid)
	}
	if err := v.Validate(); err != nil {
		return v, err
	}
	return v, nil
}
