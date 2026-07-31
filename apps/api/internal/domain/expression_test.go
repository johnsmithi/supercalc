package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/supercalc/api/internal/domain"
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

		// Exponentiation: right-associative, tighter than * and /, looser than
		// the unary sign.
		"power":                  {"2^10", 1024, nil},
		"power right assoc":      {"2^3^2", 512, nil},
		"unary binds looser":     {"-2^2", -4, nil},
		"signed exponent":        {"2^-2", 0.25, nil},
		"fractional exponent":    {"9^0.5", 3, nil},
		"power tighter than mul": {"2*3^2", 18, nil},

		// Square root takes the smallest thing that follows.
		"root":                {"√9", 3, nil},
		"root of group":       {"√(4+5)", 3, nil},
		"root binds tightest": {"√4*9", 18, nil},
		"root nests":          {"√√16", 2, nil},

		// Percent is "percent OF the left operand" for + and -, and plain division
		// by 100 everywhere else.
		"percent alone":         {"50%", 0.5, nil},
		"percent of subtrahend": {"550-90%", 55, nil},
		"percent in sum":        {"200+50%", 300, nil},
		"percent chains":        {"550-90%-10%", 49.5, nil},
		"percent in product":    {"400*25%", 100, nil},
		"percent in quotient":   {"100/50%", 200, nil},
		"percent as exponent":   {"2^50%", 1.4142135623730951, nil},
		// The multiplication consumes the percentage, so the subtraction sees a
		// plain 1 rather than "1 percent of 100".
		"percent bound tighter": {"100-2*50%", 99, nil},
		"percent repeats":       {"50%%", 0.005, nil},
		"signed percent":        {"550+-90%", 55, nil},
		// A group is a value; the % inside was already applied.
		"percent inside group": {"(550-90%)*2", 110, nil},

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

		// √ takes a primary, so a bare sign after it is malformed rather than a
		// negative root — write √(-4) if that is what you meant.
		"root of negative group": {"√(-4)", 0, domain.ErrNegativeRoot},
		"root of bare negative":  {"√-4", 0, domain.ErrMalformed},
		"root without operand":   {"√", 0, domain.ErrMalformed},
		"power without exponent": {"2^", 0, domain.ErrMalformed},
		"percent without value":  {"%", 0, domain.ErrMalformed},

		// Overflow. Unreachable before `^` existed; one keystroke away now.
		"overflow": {"9^999", 0, domain.ErrNotFinite},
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
