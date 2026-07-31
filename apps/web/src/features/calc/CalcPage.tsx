import { getSessionId } from '@/shared/session';
import { Calculator } from './Calculator';
import { useHistory } from './api';

export function CalcPage() {
  // Fires on mount: opening the page is what starts the session on the server.
  const history = useHistory();

  return (
    <div className="space-y-10">
      <Calculator />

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
            <li
              key={item.id}
              className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 py-2"
            >
              {/* min-w-0 + break-all: a long expression wraps inside the row
                  instead of widening it and pushing the page sideways. */}
              <span className="min-w-0 break-all font-mono text-sm sm:text-base">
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
          Session <code className="break-all font-mono">{getSessionId()}</code> — stored in this browser and
          in the service database. Every request carries it, so the server records that you are
          here.
        </p>
      </footer>
    </div>
  );
}
