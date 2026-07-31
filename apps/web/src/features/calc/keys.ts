/**
 * Keypad definition.
 *
 * `area` is a CSS grid-area name — the layout itself lives in the stylesheet's
 * grid-template-areas, which is the one place where the physical arrangement is
 * readable at a glance. Adding a key means one entry here and one word there.
 */
export type CalcKey = {
  /** grid-area name */
  area: string;
  /** what the key face shows */
  label: string;
  /** what it appends to the expression; absent for commands */
  insert?: string;
  /** command keys are handled by the component */
  command?: 'clear' | 'backspace' | 'equals' | 'sqrt';
  /** physical keyboard keys that trigger it (KeyboardEvent.key values) */
  keyboard: string[];
  /** visual grouping */
  tone?: 'digit' | 'operator' | 'command' | 'accent';
  ariaLabel?: string;
};

export const KEYS: CalcKey[] = [
  { area: 'clr', label: 'C', command: 'clear', keyboard: ['Escape', 'Delete'], tone: 'command', ariaLabel: 'Clear' },
  { area: 'del', label: '⌫', command: 'backspace', keyboard: ['Backspace'], tone: 'command', ariaLabel: 'Backspace' },
  { area: 'lpr', label: '(', insert: '(', keyboard: ['('], tone: 'operator' },
  { area: 'rpr', label: ')', insert: ')', keyboard: [')'], tone: 'operator' },
  // Percent is "percent OF the left operand" for + and −, the way a calculator
  // behaves: 550-90% is 55. For × and ÷ it is plain division by 100. The rule
  // lives in domain.Evaluate; the keypad just sends the character.
  { area: 'pct', label: '%', insert: '%', keyboard: ['%'], tone: 'operator', ariaLabel: 'Percent' },
  // √ applies immediately to everything entered so far and submits — no `=`
  // afterwards. That is why it is a command rather than a character to insert:
  // typing `√` in the middle of an expression is not a thing you can do here.
  // No obvious physical key for it, so `r` for root; the aria-label carries the
  // meaning for anyone who needs it spelled out.
  { area: 'sqt', label: '√', command: 'sqrt', keyboard: ['r', 'R'], tone: 'operator', ariaLabel: 'Square root of the whole expression' },

  { area: 'n7', label: '7', insert: '7', keyboard: ['7'], tone: 'digit' },
  { area: 'n8', label: '8', insert: '8', keyboard: ['8'], tone: 'digit' },
  { area: 'n9', label: '9', insert: '9', keyboard: ['9'], tone: 'digit' },
  { area: 'div', label: '÷', insert: '/', keyboard: ['/'], tone: 'operator', ariaLabel: 'Divide' },
  { area: 'mul', label: '×', insert: '*', keyboard: ['*', 'x'], tone: 'operator', ariaLabel: 'Multiply' },
  { area: 'pow', label: 'xʸ', insert: '^', keyboard: ['^'], tone: 'operator', ariaLabel: 'Exponentiation' },

  { area: 'n4', label: '4', insert: '4', keyboard: ['4'], tone: 'digit' },
  { area: 'n5', label: '5', insert: '5', keyboard: ['5'], tone: 'digit' },
  { area: 'n6', label: '6', insert: '6', keyboard: ['6'], tone: 'digit' },
  { area: 'sub', label: '−', insert: '-', keyboard: ['-'], tone: 'operator', ariaLabel: 'Subtract' },
  { area: 'add', label: '+', insert: '+', keyboard: ['+'], tone: 'operator', ariaLabel: 'Add' },
  { area: 'eq', label: '=', command: 'equals', keyboard: ['Enter', '='], tone: 'accent', ariaLabel: 'Equals' },

  { area: 'n1', label: '1', insert: '1', keyboard: ['1'], tone: 'digit' },
  { area: 'n2', label: '2', insert: '2', keyboard: ['2'], tone: 'digit' },
  { area: 'n3', label: '3', insert: '3', keyboard: ['3'], tone: 'digit' },
  { area: 'n0', label: '0', insert: '0', keyboard: ['0'], tone: 'digit' },
  { area: 'dot', label: '.', insert: '.', keyboard: ['.', ','], tone: 'digit' },
];

/** Lookup from a physical key to the calculator key it drives. */
export const KEY_BY_KEYBOARD = new Map<string, CalcKey>(
  KEYS.flatMap((key) => key.keyboard.map((k) => [k, key] as const)),
);
