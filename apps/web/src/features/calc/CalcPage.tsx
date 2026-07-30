import { useState } from 'react';

import { ApiError } from '@/shared/api/http';
import { getSessionId } from '@/shared/session';
import { useCalculate, useHistory } from './api';
import { MAX_EXPRESSION_LEN } from './model';

export function CalcPage() {
  const [expression, setExpression] = useState('2+2*2');

  // Fires on mount: opening the page is what starts the session on the server.
  const history = useHistory();
  const calculate = useCalculate();

  const submit = (event: React.FormEvent) => {
    event.preventDefault();
    if (expression.trim()) calculate.mutate(expression);
  };

  return (
    <div className="space-y-8">
      <section className="space-y-3">
        <form onSubmit={submit} className="flex gap-2">
          <input
            value={expression}
            onChange={(e) => setExpression(e.target.value)}
            maxLength={MAX_EXPRESSION_LEN}
            placeholder="(1+2)*3"
            aria-label="Expression"
            className="flex-1 rounded-md border border-slate-300 bg-white px-3 py-2 font-mono
                       text-slate-900 outline-none focus:border-slate-500
                       dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
          />
          <button
            type="submit"
            disabled={calculate.isPending || !expression.trim()}
            className="rounded-md bg-slate-900 px-4 py-2 font-medium text-white
                       disabled:opacity-40 dark:bg-slate-100 dark:text-slate-900"
          >
            {calculate.isPending ? 'Calculating…' : 'Calculate'}
          </button>
        </form>

        {calculate.data && (
          <output className="block font-mono text-2xl tabular-nums">
            {calculate.data.expression} = <strong>{calculate.data.result}</strong>
          </output>
        )}

        {calculate.error && (
          <p role="alert" className="text-sm text-red-600 dark:text-red-400">
            {calculate.error instanceof ApiError && calculate.error.fields.length > 0
              ? calculate.error.fields.map((f) => `${f.field}: ${f.message}`).join(', ')
              : calculate.error.message}
          </p>
        )}
      </section>

      <section className="space-y-3">
        <h2 className="text-sm font-semibold uppercase tracking-wide text-slate-500">History</h2>

        {history.isPending && <p className="text-sm text-slate-500">Loading…</p>}

        {history.error && (
          <p role="alert" className="text-sm text-red-600 dark:text-red-400">
            Could not load history: {history.error.message}
          </p>
        )}

        {history.data?.items.length === 0 && (
          <p className="text-sm text-slate-500">Nothing yet — the first calculation lands here.</p>
        )}

        <ul className="divide-y divide-slate-200 dark:divide-slate-800">
          {history.data?.items.map((item) => (
            <li key={item.id} className="flex items-baseline justify-between gap-4 py-2">
              <span className="font-mono">
                {item.expression} = <strong>{item.result}</strong>
              </span>
              <time
                dateTime={item.created_at.toISOString()}
                className="shrink-0 text-xs text-slate-500"
              >
                {item.created_at.toLocaleTimeString()}
              </time>
            </li>
          ))}
        </ul>
      </section>

      <footer className="border-t border-slate-200 pt-4 dark:border-slate-800">
        <p className="text-xs text-slate-500">
          Session <code className="font-mono">{getSessionId()}</code> — stored in this browser and
          in the service database. Every request carries it, so the server records that you are
          here.
        </p>
      </footer>
    </div>
  );
}
