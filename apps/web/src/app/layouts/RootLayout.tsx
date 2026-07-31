import { Outlet } from 'react-router';

import { config } from '@/shared/config';

/**
 * The single content column. 1200px is the page's design width; below that it
 * is fluid, with tighter gutters on phones where 24px of padding is a
 * meaningful share of the screen.
 */
const CONTAINER = 'mx-auto w-full max-w-[1200px] px-4 sm:px-6';

export function RootLayout() {
  return (
    // overflow-x-hidden is the backstop: no layout should scroll sideways, and
    // a single stray wide element should not be able to make the whole page do it.
    <div className="min-h-screen overflow-x-hidden bg-slate-50 text-slate-900 dark:bg-slate-950 dark:text-slate-100">
      <header className="border-b border-slate-200 dark:border-slate-800">
        <div className={`${CONTAINER} flex items-baseline justify-between py-3 sm:py-4`}>
          <h1 className="text-base font-semibold sm:text-lg">SuperCalc</h1>
          <span className="text-xs text-slate-500">{config.environment}</span>
        </div>
      </header>

      {/* Tight top padding on phones: every pixel here is one the calculator
          does not get, and it sizes itself against exactly this. */}
      <main className={`${CONTAINER} py-3 sm:py-10`}>
        {/* Pages render here. A second route needs no change to this file. */}
        <Outlet />
      </main>
    </div>
  );
}
