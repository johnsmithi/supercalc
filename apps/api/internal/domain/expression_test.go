package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/s-calc/api/internal/domain"
)

func TestEvaluate(t *testing.T) {
	tests := map[string]struct {
		expr    string
		want    float64
		wantErr error
	}{
		"integer addition":       {"1+2", 3, nil},
		"precedence":             {"2+3*4", 14, nil},
		"parentheses override":   {"(2+3)*4", 20, nil},
		"nested parentheses":     {"((1+2)*(3+4))", 21, nil},
		"decimals":               {"0.1+0.2", 0.30000000000000004, nil},
		"unary minus":            {"-5+3", -2, nil},
		"double negation":        {"--5", 5, nil},
		"minus after operator":   {"3*-2", -6, nil},
		"whitespace ignored":     {"  7  *  6  ", 42, nil},
		"division":               {"10/4", 2.5, nil},
		"left associative minus": {"10-3-2", 5, nil},

		"empty":               {"", 0, domain.ErrEmptyExpression},
		"only spaces":         {"   ", 0, domain.ErrEmptyExpression},
		"division by zero":    {"1/0", 0, domain.ErrDivisionByZero},
		"division by paren 0": {"1/(3-3)", 0, domain.ErrDivisionByZero},
		"trailing operator":   {"1+", 0, domain.ErrMalformed},
		"unbalanced open":     {"(1+2", 0, domain.ErrMalformed},
		"unbalanced close":    {"1+2)", 0, domain.ErrMalformed},
		"letters":             {"2+a", 0, domain.ErrMalformed},
		"double dot":          {"1.2.3", 0, domain.ErrMalformed},
		"bare operator":       {"*", 0, domain.ErrMalformed},
		"code injection":      {"os.Exit(1)", 0, domain.ErrMalformed},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.Evaluate(tc.expr)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Evaluate(%q) err = %v, want %v", tc.expr, err, tc.wantErr)
			}
			if tc.wantErr == nil && got != tc.want {
				t.Errorf("Evaluate(%q) = %v, want %v", tc.expr, got, tc.want)
			}
		})
	}
}

func TestEvaluate_RejectsOversizedInput(t *testing.T) {
	t.Parallel()

	expr := strings.Repeat("1+", domain.MaxExpressionLen) + "1"

	if _, err := domain.Evaluate(expr); !errors.Is(err, domain.ErrExpressionTooLong) {
		t.Fatalf("err = %v, want ErrExpressionTooLong", err)
	}
}

func TestNewCalculation(t *testing.T) {
	t.Parallel()

	c, err := domain.NewCalculation("cid", "sid", "2*21")
	if err != nil {
		t.Fatalf("NewCalculation: %v", err)
	}
	if c.Result != 42 {
		t.Errorf("Result = %v, want 42", c.Result)
	}
	if c.SessionID != "sid" {
		t.Errorf("SessionID = %q, want sid", c.SessionID)
	}

	if _, err := domain.NewCalculation("cid", "sid", "1/0"); !errors.Is(err, domain.ErrDivisionByZero) {
		t.Errorf("err = %v, want ErrDivisionByZero", err)
	}
}
