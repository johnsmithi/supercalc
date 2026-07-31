package domain

import (
	"math"
	"strconv"
	"strings"
	"unicode"
)

// Operator runes the parser understands beyond the ASCII four. Unexported:
// nothing outside the parser has any use for them.
const (
	runePower   = '^'
	runeRoot    = '√'
	runePercent = '%'
)

// Evaluate computes an arithmetic expression.
//
// Supported: + - * / , parentheses, unary sign, ^ (exponentiation),
// √ (square root) and % (percent).
//
// A recursive-descent parser rather than any form of eval: the input comes from
// the network, and handing user text to an interpreter is how calculators grow
// remote code execution.
//
// Grammar:
//
//	expr    := term (('+' | '-') term)*
//	term    := factor (('*' | '/') factor)*
//	factor  := ('+' | '-')* power
//	power   := postfix ('^' factor)?     right-associative; the exponent may be signed
//	postfix := primary '%'*
//	primary := number | '(' expr ')' | '√' primary
//
// Three choices worth stating, because calculators disagree about all of them:
//
//   - `^` is right-associative and binds tighter than * and /, but looser than
//     the unary sign: 2^3^2 is 512, and -2^2 is -4, matching mathematical
//     convention rather than left-to-right evaluation.
//   - `√` takes the smallest thing that follows — a number, a parenthesised
//     group, or another √. So √4*9 is 18, not 6, and √(4*9) is what you write
//     for the other reading.
//   - `%` means "percent OF the left-hand operand" for + and -, which is what
//     people expect from a calculator: 550-90% is 55, not 549.1. See the
//     operand type for exactly how far that reaches.
func Evaluate(expression string) (float64, error) {
	trimmed := strings.TrimSpace(expression)
	if trimmed == "" {
		return 0, ErrEmptyExpression
	}
	if len([]rune(trimmed)) > MaxExpressionLen {
		return 0, ErrExpressionTooLong
	}

	p := &parser{input: []rune(trimmed)}

	parsed, err := p.parseExpr()
	if err != nil {
		return 0, err
	}
	p.skipSpaces()
	if p.pos != len(p.input) {
		return 0, ErrMalformed // trailing junk, e.g. "1+2)"
	}

	value := parsed.resolve()

	// Overflow produces ±Inf rather than an error in Go, and encoding/json
	// refuses to marshal it — so reject it here instead of failing at the
	// response boundary. Reachable in one keystroke since `^` exists: 9^999.
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, ErrNotFinite
	}
	return value, nil
}

// operand is a parsed value plus whether it was written as a percentage.
//
// A percentage is not a value until something says what it is a percentage OF,
// so the flag has to travel with it. `value` stays the number as written — 90
// for "90%", not 0.9 — because the enclosing operation decides what to do:
//
//	a + b%    a + a*b/100      "b percent of a", added
//	a - b%    a - a*b/100      the case that started this: 550-90% is 55
//	a * b%    a * (b/100)      unchanged from plain division by 100
//	a / b%    a / (b/100)
//	a ^ b%    a ^ (b/100)
//	b%        b/100            nothing to take a percentage of
//
// Keeping the raw number also keeps the arithmetic exact where it matters:
// 550*90/100 is 495 on the nose, while 550*(90/100) is 495.00000000000006.
//
// The flag is consumed by the first binary operator that applies it: in
// 100-2*50% the percent belongs to the multiplication, so the subtraction sees
// a plain 1 and the answer is 99.
type operand struct {
	value   float64
	percent bool
}

// resolve returns the operand's own value, with no left-hand context to be a
// percentage of.
func (o operand) resolve() float64 {
	if o.percent {
		return o.value / 100
	}
	return o.value
}

// plain wraps a value that is definitely not a percentage.
func plain(v float64) operand { return operand{value: v} }

type parser struct {
	input []rune
	pos   int
}

func (p *parser) skipSpaces() {
	for p.pos < len(p.input) && unicode.IsSpace(p.input[p.pos]) {
		p.pos++
	}
}

func (p *parser) peek() (rune, bool) {
	p.skipSpaces()
	if p.pos >= len(p.input) {
		return 0, false
	}
	return p.input[p.pos], true
}

func (p *parser) parseExpr() (operand, error) {
	left, err := p.parseTerm()
	if err != nil {
		return operand{}, err
	}
	for {
		op, ok := p.peek()
		if !ok || (op != '+' && op != '-') {
			return left, nil
		}
		p.pos++

		right, err := p.parseTerm()
		if err != nil {
			return operand{}, err
		}

		l := left.resolve()

		// The one place the percentage learns what it is a percentage of.
		r := right.resolve()
		if right.percent {
			r = l * right.value / 100
		}

		if op == '+' {
			l += r
		} else {
			l -= r
		}
		left = plain(l)
	}
}

func (p *parser) parseTerm() (operand, error) {
	left, err := p.parseFactor()
	if err != nil {
		return operand{}, err
	}
	for {
		op, ok := p.peek()
		if !ok || (op != '*' && op != '/') {
			return left, nil
		}
		p.pos++

		right, err := p.parseFactor()
		if err != nil {
			return operand{}, err
		}

		l, r := left.resolve(), right.resolve()
		if op == '/' {
			if r == 0 {
				return operand{}, ErrDivisionByZero
			}
			left = plain(l / r)
			continue
		}
		left = plain(l * r)
	}
}

func (p *parser) parseFactor() (operand, error) {
	sign := 1.0
	for {
		c, ok := p.peek()
		if !ok {
			return operand{}, ErrMalformed
		}
		if c == '-' {
			sign = -sign
			p.pos++
			continue
		}
		if c == '+' {
			p.pos++
			continue
		}
		break
	}

	v, err := p.parsePower()
	if err != nil {
		return operand{}, err
	}
	// The sign applies to the number as written, so "-90%" stays a percentage.
	return operand{value: sign * v.value, percent: v.percent}, nil
}

// parsePower recurses into parseFactor for the exponent, which is what makes
// `^` right-associative and lets the exponent carry its own sign (2^-3).
func (p *parser) parsePower() (operand, error) {
	base, err := p.parsePostfix()
	if err != nil {
		return operand{}, err
	}

	c, ok := p.peek()
	if !ok || c != runePower {
		return base, nil
	}
	p.pos++

	exponent, err := p.parseFactor()
	if err != nil {
		return operand{}, err
	}
	return plain(math.Pow(base.resolve(), exponent.resolve())), nil
}

// parsePostfix consumes trailing percent signs. Repeats compose: 50%% is
// 0.005 on its own, and "half a percent of" in a sum.
func (p *parser) parsePostfix() (operand, error) {
	v, err := p.parsePrimary()
	if err != nil {
		return operand{}, err
	}
	for {
		c, ok := p.peek()
		if !ok || c != runePercent {
			return v, nil
		}
		p.pos++
		v = operand{value: v.resolve(), percent: true}
	}
}

func (p *parser) parsePrimary() (operand, error) {
	c, ok := p.peek()
	if !ok {
		return operand{}, ErrMalformed
	}

	if c == runeRoot {
		p.pos++
		// Recursing into parsePrimary, not parseFactor: √ grabs the smallest
		// thing that follows, so √4*9 is (√4)*9. It still nests — √√16 is 2.
		inner, err := p.parsePrimary()
		if err != nil {
			return operand{}, err
		}
		value := inner.resolve()
		if value < 0 {
			// math.Sqrt would return NaN, which would surface far from here as
			// an unserialisable result rather than as "you asked for √-1".
			return operand{}, ErrNegativeRoot
		}
		return plain(math.Sqrt(value)), nil
	}

	if c == '(' {
		p.pos++
		value, err := p.parseExpr()
		if err != nil {
			return operand{}, err
		}
		next, ok := p.peek()
		if !ok || next != ')' {
			return operand{}, ErrMalformed
		}
		p.pos++
		// A group is a value, not a percentage — any % inside was already
		// consumed by the operation it belonged to.
		return plain(value.resolve()), nil
	}

	return p.parseNumber()
}

func (p *parser) parseNumber() (operand, error) {
	p.skipSpaces()
	start := p.pos

	for p.pos < len(p.input) {
		c := p.input[p.pos]
		if c >= '0' && c <= '9' || c == '.' {
			p.pos++
			continue
		}
		break
	}
	if start == p.pos {
		return operand{}, ErrMalformed
	}

	// strconv rejects "1.2.3" and other shapes the scan above lets through.
	value, err := strconv.ParseFloat(string(p.input[start:p.pos]), 64)
	if err != nil {
		return operand{}, ErrMalformed
	}
	return plain(value), nil
}
