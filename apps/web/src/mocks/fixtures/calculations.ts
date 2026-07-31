/**
 * Recorded responses for mock mode.
 *
 * These are transcripts, not computations. The arithmetic has exactly one
 * implementation — `internal/domain/expression.go` in the service — and the
 * frontend never reproduces it. A second parser in TypeScript would drift from
 * the Go one silently, and a mock that answers confidently but differently is
 * worse than a mock that admits it does not know.
 *
 * Values here were produced by the real service, so they carry its behaviour
 * including float artefacts like 0.1+0.2.
 *
 * Add a line when you need a new expression in mock mode; anything not listed
 * returns 501 with a pointer back to this file.
 */
export type RecordedResponse = { result: number } | { error: string };

export const RECORDED: Record<string, RecordedResponse> = {
  '2+2*2': { result: 6 },
  '(1+2)*(3+4)': { result: 21 },
  '6*7': { result: 42 },
  '10/4': { result: 2.5 },
  '100-1': { result: 99 },
  '0.1+0.2': { result: 0.30000000000000004 },
  '-5+3': { result: -2 },
  '2*21': { result: 42 },
  '1+2': { result: 3 },
  '9*9': { result: 81 },

  // Exponentiation — right-associative, looser than the unary sign.
  '2^10': { result: 1024 },
  '2^3^2': { result: 512 },
  '-2^2': { result: -4 },
  '9^0.5': { result: 3 },

  // Square root. The keypad always submits the parenthesised form, because √
  // applies to the whole expression entered so far — so these are the shapes
  // mock mode actually sees.
  '√(9)': { result: 3 },
  '√(4)': { result: 2 },
  '√(16)': { result: 4 },
  '√(25)': { result: 5 },
  '√(81)': { result: 9 },
  '√(100)': { result: 10 },
  '√(2)': { result: 1.4142135623730951 },
  '√(4+5)': { result: 3 },
  '√(√(81))': { result: 3 },

  // Typed forms, still valid for anyone driving the API directly.
  '√9': { result: 3 },
  '√4*9': { result: 18 },
  '√√16': { result: 2 },

  // Percent — "percent OF the left operand" for + and −, plain /100 elsewhere.
  '50%': { result: 0.5 },
  '550-90%': { result: 55 },
  '200+10%': { result: 220 },
  '200+50%': { result: 300 },
  '550-90%-10%': { result: 49.5 },
  '400*25%': { result: 100 },
  '100/50%': { result: 200 },

  // Error paths, so the failure UI can be built without a backend either.
  '1/0': { error: 'division by zero: invalid' },
  '1+': { error: 'expression is malformed: invalid' },
  '(1+2': { error: 'expression is malformed: invalid' },
  '√(-4)': { error: 'square root of a negative number: invalid' },
  '9^999': { error: 'result is not a finite number: invalid' },
};
