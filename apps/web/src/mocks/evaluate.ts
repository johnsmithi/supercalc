/**
 * Mock-mode evaluator: a small recursive-descent parser mirroring the service's
 * grammar (+ - * / , parentheses, unary sign).
 *
 * Not `new Function` / `eval`, even though this only ever runs in a developer's
 * own browser: the service refuses to hand user text to an interpreter, and a
 * mock that takes the shortcut teaches the wrong shape to whoever copies it.
 *
 * Returns null for anything malformed, matching the service's 400.
 */
export function evaluate(input: string): number | null {
  const src = input.trim();
  if (!src) return null;

  let pos = 0;

  const skip = () => {
    while (pos < src.length && /\s/.test(src[pos] ?? '')) pos++;
  };
  const peek = (): string | null => {
    skip();
    return pos < src.length ? (src[pos] ?? null) : null;
  };

  const parseNumber = (): number | null => {
    skip();
    const start = pos;
    while (pos < src.length && /[\d.]/.test(src[pos] ?? '')) pos++;
    if (start === pos) return null;

    const value = Number(src.slice(start, pos));
    return Number.isFinite(value) ? value : null;
  };

  const parsePrimary = (): number | null => {
    const c = peek();
    if (c === null) return null;

    if (c === '(') {
      pos++;
      const value = parseExpr();
      if (value === null || peek() !== ')') return null;
      pos++;
      return value;
    }
    return parseNumber();
  };

  const parseFactor = (): number | null => {
    let sign = 1;
    for (;;) {
      const c = peek();
      if (c === '-') {
        sign = -sign;
        pos++;
      } else if (c === '+') {
        pos++;
      } else {
        break;
      }
    }
    const value = parsePrimary();
    return value === null ? null : sign * value;
  };

  const parseTerm = (): number | null => {
    let left = parseFactor();
    if (left === null) return null;

    for (;;) {
      const op = peek();
      if (op !== '*' && op !== '/') return left;
      pos++;

      const right = parseFactor();
      if (right === null) return null;
      if (op === '/' && right === 0) return null; // matches ErrDivisionByZero
      left = op === '*' ? left * right : left / right;
    }
  };

  const parseExpr = (): number | null => {
    let left = parseTerm();
    if (left === null) return null;

    for (;;) {
      const op = peek();
      if (op !== '+' && op !== '-') return left;
      pos++;

      const right = parseTerm();
      if (right === null) return null;
      left = op === '+' ? left + right : left - right;
    }
  };

  const result = parseExpr();
  skip();

  if (result === null || pos !== src.length) return null; // trailing junk
  return Number.isFinite(result) ? result : null;
}
