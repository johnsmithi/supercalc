import { useCallback, useEffect, useState } from 'react';

import { ApiError } from '@/shared/api/http';
import { useCalculate } from './api';
import { KEY_BY_KEYBOARD, KEYS, type CalcKey } from './keys';
import { MAX_EXPRESSION_LEN } from './model';
import styles from './Calculator.module.css';

/** Characters the panel can show at once. Older input scrolls off the left. */
const CELLS = 16;

/** Display symbols differ from what the service parses: × is *, ÷ is /. */
const DISPLAY_SYMBOL: Record<string, string> = { '*': '×', '/': '÷' };

export function Calculator() {
  const [expression, setExpression] = useState('');
  const [result, setResult] = useState<number | null>(null);
  const [pressed, setPressed] = useState<string | null>(null);

  const calculate = useCalculate();

  const press = useCallback(
    (key: CalcKey) => {
      if (key.command === 'clear') {
        setExpression('');
        setResult(null);
        calculate.reset();
        return;
      }

      if (key.command === 'backspace') {
        setExpression((current) => current.slice(0, -1));
        setResult(null);
        return;
      }

      if (key.command === 'equals') {
        if (!expression.trim() || calculate.isPending) return;
        calculate.mutate(expression, { onSuccess: (c) => setResult(c.result) });
        return;
      }

      if (key.insert) {
        setResult(null);
        setExpression((current) =>
          current.length >= MAX_EXPRESSION_LEN ? current : current + key.insert,
        );
      }
    },
    [expression, calculate],
  );

  // A real subscription to a browser API — the one thing effects are for.
  // Driving the same `press` as the mouse keeps one code path for both.
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.metaKey || event.ctrlKey || event.altKey) return;

      const key = KEY_BY_KEYBOARD.get(event.key);
      if (!key) return;

      event.preventDefault();
      setPressed(key.area);
      press(key);
    };
    const onKeyUp = () => setPressed(null);

    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('keyup', onKeyUp);
    return () => {
      window.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('keyup', onKeyUp);
    };
  }, [press]);

  const typed = toDisplay(expression);
  const shown = result !== null ? formatResult(result) : typed;
  const cells = padCells(shown.slice(-CELLS));

  // The secondary line carries whatever the main panel cannot: the expression
  // behind a result, or the head of an expression too long for sixteen cells.
  const subline = result !== null ? `${typed} =` : typed.length > CELLS ? typed : NBSP;

  return (
    <section className={styles.shell} aria-label="Calculator">
      <div className={styles.subline} aria-hidden="true">
        {subline}
      </div>

      {/* One live region for the whole panel: a screen reader should hear the
          value, not sixteen separate cells. */}
      <div className={styles.screen} role="status" aria-live="polite" aria-label={shown || 'empty'}>
        {/* Index as key is correct here for once: these are sixteen fixed
            physical cells, so position IS the identity. */}
        {cells.map((char, index) => (
          <span key={index} className={styles.cell}>
            {char}
          </span>
        ))}
      </div>

      <div className={styles.pad}>
        {KEYS.map((key) => (
          <button
            key={key.area}
            type="button"
            style={{ '--area': key.area } as React.CSSProperties}
            className={`${styles.key} ${key.tone ? (styles[key.tone] ?? '') : ''}`}
            data-pressed={pressed === key.area ? 'true' : undefined}
            aria-label={key.ariaLabel ?? key.label}
            disabled={key.command === 'equals' && calculate.isPending}
            onClick={() => press(key)}
          >
            {key.label}
          </button>
        ))}
      </div>

      {calculate.error && (
        <p role="alert" className="mt-4 text-sm text-red-300">
          {calculate.error instanceof ApiError && calculate.error.fields.length > 0
            ? calculate.error.fields.map((f) => `${f.field}: ${f.message}`).join(', ')
            : calculate.error.message}
        </p>
      )}
    </section>
  );
}

/** Swap the parser's operators for the ones printed on the keys. */
function toDisplay(expression: string): string {
  return [...expression].map((c) => DISPLAY_SYMBOL[c] ?? c).join('');
}

/**
 * Fit the number the service returned into the panel.
 *
 * Presentation, not arithmetic: it chooses a notation for a value already
 * computed server-side, and never derives one. A calculator that silently
 * rounds is lying, so anything that cannot be shown in 16 cells becomes the
 * error the hardware would have shown.
 */
function formatResult(value: number): string {
  const plain = String(value);
  if (plain.length <= CELLS) return plain;

  const exponential = value.toExponential(8);
  return exponential.length <= CELLS ? exponential : 'E';
}

/**
 * Right-align into the fixed cells.
 *
 * Blanks are non-breaking spaces, not plain ones: an empty cell still has to
 * occupy its slot, and a collapsed cell is what left the panel flat on load.
 */
function padCells(text: string): string[] {
  return text.padStart(CELLS, NBSP).slice(0, CELLS).split('');
}

const NBSP = '\u00A0';
