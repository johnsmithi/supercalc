import { Outlet } from 'react-router';

import { config } from '@/shared/config';

export function RootLayout() {
  return (
    <div className="min-h-screen bg-slate-50 text-slate-900 dark:bg-slate-950 dark:text-slate-100">
      <header className="border-b border-slate-200 dark:border-slate-800">
        <div className="mx-auto flex max-w-2xl items-baseline justify-between px-6 py-4">
          <h1 className="text-lg font-semibold">s-calc</h1>
          <span className="text-xs text-slate-500">{config.environment}</span>
        </div>
      </header>

      <main className="mx-auto max-w-2xl px-6 py-8">
        {/* Pages render here. A second route needs no change to this file. */}
        <Outlet />
      </main>
    </div>
  );
}
