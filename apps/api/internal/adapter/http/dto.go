package httpapi

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/supercalc/api/internal/domain"
)

// FieldError is one validation failure, shaped for the response body.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (e FieldError) Error() string { return e.Field + ": " + e.Message }

// CalcRequest is the body of POST /api/calc.
//
// Validation is a plain method, not struct tags: rules stay checkable by the
// compiler, greppable, and testable, and errors.Join reports every problem at
// once instead of only the first.
type CalcRequest struct {
	Expression string `json:"expression"`
}

func (r CalcRequest) Validate() error {
	var errs []error

	switch {
	case strings.TrimSpace(r.Expression) == "":
		errs = append(errs, FieldError{"expression", "required"})
	// Runes, not bytes: √ is three bytes in UTF-8, so a byte count would reject
	// expressions the domain happily accepts.
	case utf8.RuneCountInString(r.Expression) > domain.MaxExpressionLen:
		errs = append(errs, FieldError{"expression",
			fmt.Sprintf("must be at most %d characters", domain.MaxExpressionLen)})
	}

	if len(errs) == 0 {
		return nil
	}
	// Wrapping in ErrInvalid lets the error mapper return 400 without knowing
	// what a FieldError is, while errors.As can still dig the list out.
	return fmt.Errorf("%w: %w", domain.ErrInvalid, errors.Join(errs...))
}

type CalculationResponse struct {
	ID         string    `json:"id"`
	SessionID  string    `json:"session_id"`
	Expression string    `json:"expression"`
	Result     float64   `json:"result"`
	CreatedAt  time.Time `json:"created_at"`
}

type HistoryResponse struct {
	SessionID string                `json:"session_id"`
	Items     []CalculationResponse `json:"items"`
}

func toCalculationResponse(c domain.Calculation) CalculationResponse {
	return CalculationResponse{
		ID:         c.ID,
		SessionID:  c.SessionID,
		Expression: c.Expression,
		Result:     c.Result,
		CreatedAt:  c.CreatedAt,
	}
}

func toHistoryResponse(sessionID string, items []domain.Calculation) HistoryResponse {
	out := make([]CalculationResponse, 0, len(items))
	for _, c := range items {
		out = append(out, toCalculationResponse(c))
	}
	return HistoryResponse{SessionID: sessionID, Items: out}
}
