package domain

import (
	"errors"
	"fmt"
)

// Sentinel errors. Specific errors wrap a general category, so adapter/http can
// map on the category (errors.Is(err, ErrInvalid) → 400) while logs keep the
// specific cause. Adding a new specific error then needs no change to the HTTP
// mapping.
var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
	ErrInvalid  = errors.New("invalid")

	ErrEmptyExpression   = fmt.Errorf("expression is empty: %w", ErrInvalid)
	ErrExpressionTooLong = fmt.Errorf("expression is too long: %w", ErrInvalid)
	ErrMalformed         = fmt.Errorf("expression is malformed: %w", ErrInvalid)
	ErrDivisionByZero    = fmt.Errorf("division by zero: %w", ErrInvalid)
	ErrNegativeRoot      = fmt.Errorf("square root of a negative number: %w", ErrInvalid)
	ErrNotFinite         = fmt.Errorf("result is not a finite number: %w", ErrInvalid)
	ErrInvalidSessionID  = fmt.Errorf("session id is not a valid UUID: %w", ErrInvalid)
)
