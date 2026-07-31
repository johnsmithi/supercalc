package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/supercalc/api/internal/domain"
)

var errInternal = errors.New("internal error")

// problem is RFC 9457 problem details.
type problem struct {
	Type   string       `json:"type"`
	Title  string       `json:"title"`
	Status int          `json:"status"`
	Detail string       `json:"detail,omitempty"`
	Fields []FieldError `json:"fields,omitempty"`
}

// writeError is the single place domain errors become HTTP status codes.
// Handlers never choose a status themselves, so adding a domain error needs no
// change to any handler.
func writeError(w http.ResponseWriter, r *http.Request, err error, log *slog.Logger) {
	status, title := http.StatusInternalServerError, "internal error"

	switch {
	case errors.Is(err, domain.ErrNotFound):
		status, title = http.StatusNotFound, "not found"
	case errors.Is(err, domain.ErrInvalid):
		status, title = http.StatusBadRequest, "invalid request"
	case errors.Is(err, domain.ErrConflict):
		status, title = http.StatusConflict, "conflict"
	case errors.Is(err, context.DeadlineExceeded):
		status, title = http.StatusGatewayTimeout, "upstream timeout"
	}

	body := problem{Type: "about:blank", Title: title, Status: status}
	if status < http.StatusInternalServerError {
		// Safe to expose: domain errors carry no internals.
		body.Detail = err.Error()
		body.Fields = collectFieldErrors(err)
	} else {
		// 5xx messages often contain a query, a host or a driver message. Log
		// it, return nothing specific.
		log.ErrorContext(r.Context(), "request failed", "err", err)
	}

	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// collectFieldErrors walks the tree errors.Join builds, so every field problem
// reaches the client rather than only the first.
func collectFieldErrors(err error) []FieldError {
	if err == nil {
		return nil
	}

	// A type assertion on this node, deliberately not errors.As: As searches the
	// whole tree, so calling it at every level of the walk reported the same
	// field error once per level above it — one empty field came back three
	// times.
	if fe, ok := err.(FieldError); ok {
		return []FieldError{fe}
	}

	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		var out []FieldError
		for _, e := range joined.Unwrap() {
			out = append(out, collectFieldErrors(e)...)
		}
		return out
	}
	if unwrapped := errors.Unwrap(err); unwrapped != nil {
		return collectFieldErrors(unwrapped)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
