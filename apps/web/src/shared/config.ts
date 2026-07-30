export type AppConfig = {
  apiUrl: string;
  environment: string;
  sentryDsn?: string;
};

declare global {
  interface Window {
    __APP_CONFIG__?: Partial<AppConfig>;
  }
}

const runtime = window.__APP_CONFIG__;

// Runtime config first, build-time env as the fallback.
//
// Vite inlines import.meta.env at BUILD time, which taken literally would mean
// one image per environment. Reading window.__APP_CONFIG__ first — written by
// the container entrypoint at startup — is what lets one image be promoted from
// staging to production unchanged.
export const config: AppConfig = {
  apiUrl: runtime?.apiUrl || import.meta.env.VITE_API_URL || '/api',
  environment: runtime?.environment || import.meta.env.MODE,
  sentryDsn: runtime?.sentryDsn || import.meta.env.VITE_SENTRY_DSN,
};

/**
 * Mock mode is a development-only mode by definition.
 *
 * The `import.meta.env.DEV` guard is not redundant: it is a literal `false` in a
 * production build, which lets the bundler statically eliminate the dynamic
 * `import('@/mocks/browser')` and keep MSW (~420 kB) out of `dist` entirely.
 * Testing `VITE_API_MODE` alone drops the *call* but still emits the chunk.
 */
export const isMockMode = import.meta.env.DEV && import.meta.env.VITE_API_MODE === 'mock';
