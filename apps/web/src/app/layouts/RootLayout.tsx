import { Outlet } from 'react-router';

import { config } from '@/shared/config';

/** The single content column. 1200px is the page's design width. */
const CONTAINER = 'mx-auto w-full max-w-[1200px] px-6';

export function RootLayout() {
  return (
    <div className="min-h-screen bg-slate-50 text-slate-900 dark:bg-slate-950 dark:text-slate-100">
      <header className="border-b border-slate-200 dark:border-slate-800">
        <div className={`${CONTAINER} flex items-baseline justify-between py-4`}>
          <h1 className="text-lg font-semibold">SuperCalc</h1>
          <span className="text-xs text-slate-500">{config.environment}</span>
        </div>
      </header>

      <main className={`${CONTAINER} py-10`}>
        {/* Pages render here. A second route needs no change to this file. */}
        <Outlet />
      </main>
    </div>
  );
}
