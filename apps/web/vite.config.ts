import path from 'node:path';
import { defineConfig, loadEnv } from 'vite';
import react, { reactCompilerPreset } from '@vitejs/plugin-react';
import babel from '@rolldown/plugin-babel';
import tailwindcss from '@tailwindcss/vite';

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), '');

  return {
    plugins: [
      react(),
      // React Compiler: memoisation is handled at build time, which is why
      // there is no useMemo / useCallback / memo anywhere in src/.
      //
      // Since @vitejs/plugin-react 6 (Vite 8, rolldown) this is a separate
      // babel plugin rather than the old `react({ babel: { plugins: [...] } })`
      // option.
      babel({ presets: [reactCompilerPreset()] }),
      tailwindcss(),
    ],

    resolve: {
      alias: {
        // Order matters: the more specific alias must come first.
        //
        // Outside mock mode the MSW worker module is swapped for a stub. The
        // dynamic import is already unreachable code, but rolldown still emits
        // the imported module as a chunk — this is what keeps ~420 kB of MSW
        // out of dist rather than merely unreferenced inside it.
        ...(mode === 'mock'
          ? {}
          : {
              '@/mocks/browser': path.resolve(import.meta.dirname, './src/mocks/browser.noop.ts'),
            }),
        '@': path.resolve(import.meta.dirname, './src'),
      },
    },

    server: {
      // Required, or Vite binds to 127.0.0.1 inside the container and the
      // published port looks dead from the host.
      host: true,
      port: 5173,
      // In mock mode MSW answers in the browser, so there is nothing to proxy.
      // Otherwise /api goes to the Go service — same origin for the browser,
      // which is why CORS never comes up.
      proxy:
        env.VITE_API_MODE === 'mock'
          ? undefined
          : {
              '/api': {
                target: env.API_PROXY_TARGET ?? 'http://localhost:8080',
                changeOrigin: true,
              },
            },
    },

    build: { sourcemap: true },
  };
});
