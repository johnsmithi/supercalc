package domain

import (
	"math"
	"strconv"
	"strings"
	"unicode"
)

// Evaluate computes an arithmetic expression: + - * / , parentheses, decimals
// and unary sign.
//
// A recursive-descent parser rather than any form of eval: the input comes from
// the network, and handing user text to an interpreter is how calculators grow
// remote code execution.
//
// Grammar:
//
//	expr    := term (('+' | '-') term)*
//	term    := factor (('*' | '/') factor)*
//	factor  := ('+' | '-')* primary
//	primary := number | '(' expr ')'
func Evaluate(expression string) (float64, error) {
	trimmed := strings.TrimSpace(expression)
	if trimmed == "" {
		return 0, ErrEmptyExpression
	}
	if len(trimmed) > MaxExpressionLen {
		return 0, ErrExpressionTooLong
	}

	p := &parser{input: []rune(trimmed)}

	value, err := p.parseExpr()
	if err != nil {
		return 0, err
	}
	p.skipSpaces()
	if p.pos != len(p.input) {
		return 0, ErrMalformed // trailing junk, e.g. "1+2)"
	}

	// Overflow produces ±Inf rather than an error in Go, and encoding/json
	// refuses to marshal it — so reject it here instead of failing at the
	// response boundary.
	//
	// Currently unreachable: MaxExpressionLen caps the input at 256 characters,
	// and no expression that short can exceed ~1e250. Kept because it is the
	// guard that has to exist if that limit is ever raised, and because a
	// silently unserialisable result is a worse failure than a 400.
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, ErrNotFinite
	}
	return value, nil
}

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

func (p *parser) parseExpr() (float64, error) {
	left, err := p.parseTerm()
	if err != nil {
		return 0, err
	}
	for {
		op, ok := p.peek()
		if !ok || (op != '+' && op != '-') {
			return left, nil
		}
		p.pos++

		right, err := p.parseTerm()
		if err != nil {
			return 0, err
		}
		if op == '+' {
			left += right
		} else {
			left -= right
		}
	}
}

func (p *parser) parseTerm() (float64, error) {
	left, err := p.parseFactor()
	if err != nil {
		return 0, err
	}
	for {
		op, ok := p.peek()
		if !ok || (op != '*' && op != '/') {
			return left, nil
		}
		p.pos++

		right, err := p.parseFactor()
		if err != nil {
			return 0, err
		}
		if op == '/' {
			if right == 0 {
				return 0, ErrDivisionByZero
			}
			left /= right
			continue
		}
		left *= right
	}
}

func (p *parser) parseFactor() (float64, error) {
	sign := 1.0
	for {
		c, ok := p.peek()
		if !ok {
			return 0, ErrMalformed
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

	value, err := p.parsePrimary()
	if err != nil {
		return 0, err
	}
	return sign * value, nil
}

func (p *parser) parsePrimary() (float64, error) {
	c, ok := p.peek()
	if !ok {
		return 0, ErrMalformed
	}

	if c == '(' {
		p.pos++
		value, err := p.parseExpr()
		if err != nil {
			return 0, err
		}
		next, ok := p.peek()
		if !ok || next != ')' {
			return 0, ErrMalformed
		}
		p.pos++
		return value, nil
	}

	return p.parseNumber()
}

func (p *parser) parseNumber() (float64, error) {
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
		return 0, ErrMalformed
	}

	// strconv rejects "1.2.3" and other shapes the scan above lets through.
	value, err := strconv.ParseFloat(string(p.input[start:p.pos]), 64)
	if err != nil {
		return 0, ErrMalformed
	}
	return value, nil
}
