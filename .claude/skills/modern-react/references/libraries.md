# Libraries and setup

## Scaffold

```bash
npm create vite@latest my-app -- --template react-ts
cd my-app && npm install
```

Runtime deps:

```bash
npm i react-router @tanstack/react-query react-hook-form zod @hookform/resolvers
```

Dev deps:

```bash
npm i -D tailwindcss @tailwindcss/vite \
  babel-plugin-react-compiler eslint-plugin-react-hooks@latest \
  vitest @vitest/coverage-v8 jsdom \
  @testing-library/react @testing-library/user-event @testing-library/jest-dom \
  msw @playwright/test prettier
npx msw init public/ --save
```

## Why each choice

**Vite** — CRA is discontinued; Vite is the default for SPAs. Use Next.js instead only
when SSR, SEO, or RSC actually matter; for an authenticated internal app it's overhead.

**React Router (data mode, v7+)** — loaders, actions, nested layouts, and a migration path
to framework mode/RSC later without changing routing library.

**TanStack Query** — caching, deduplication, retries, invalidation, background refetch.
Replacing it with hand-rolled `useEffect` fetching means reimplementing all of that,
badly. It also removes the main reason people install a global store.

**Zustand** (only when needed) — small, no provider, no boilerplate. Reach for it after
local state, URL state, and the query cache have been ruled out.

**react-hook-form + zod** — uncontrolled inputs mean typing doesn't re-render the form;
zod gives one schema that produces both runtime validation and the TypeScript type.

**Tailwind v4** — no runtime cost, no naming debates, and it survives RSC. Runtime
CSS-in-JS (styled-components, emotion) is being phased out for exactly those reasons.

**shadcn/ui** — components are copied into `shared/ui`, so they're yours to edit. No
fighting a component library's opinions through prop escape hatches.

**MSW** — intercepts at the network layer, so the same handlers serve mock dev mode,
Vitest, and Playwright. Mocking `fetch` by hand gives you three divergent mock systems.

**Vitest** — shares Vite's transform pipeline, so no second build config to maintain.

## Config files

### `vite.config.ts`

```ts
import { defineConfig, loadEnv } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import path from 'node:path';

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), '');

  return {
    plugins: [
      react(),
      // Since @vitejs/plugin-react 6 (Vite 8, rolldown) the React Compiler is a
      // separate babel plugin; the old react({ babel: { plugins: [...] } })
      // option is gone. Needs @rolldown/plugin-babel + @babel/core installed.
      babel({ presets: [reactCompilerPreset()] }),
      tailwindcss(),
    ],
    resolve: { alias: { '@': path.resolve(__dirname, './src') } },
    server: {
      host: true,          // required so the dev server is reachable from Docker
      port: 5173,
      proxy: env.VITE_API_MODE === 'mock' ? undefined : {
        '/api': {
          target: env.API_PROXY_TARGET ?? 'http://localhost:8080',
          changeOrigin: true,
        },
      },
    },
    build: { sourcemap: true },
  };
});
```

The proxy is what lets every mode use the same relative `/api` base URL — no CORS setup,
no environment-specific absolute URLs in the code.

### `tsconfig.json` essentials

```json
{
  "compilerOptions": {
    "strict": true,
    "noUncheckedIndexedAccess": true,
    "noUnusedLocals": true,
    "verbatimModuleSyntax": true,
    "jsx": "react-jsx",
    "paths": { "@/*": ["./src/*"] }
  }
}
```

`noUncheckedIndexedAccess` catches the single most common runtime crash in React code:
`items[0].name` on an empty array.

### `eslint.config.js` (flat)

```js
import js from '@eslint/js';
import ts from 'typescript-eslint';
import react from 'eslint-plugin-react';
import reactHooks from 'eslint-plugin-react-hooks';

export default ts.config(
  js.configs.recommended,
  ...ts.configs.recommendedTypeChecked,
  react.configs.flat.recommended,
  // The plugin still ships eslintrc-shaped configs at the top level; the flat
  // ones live under configs.flat. Picking the wrong one fails with
  // "plugins must be an object".
  reactHooks.configs.flat['recommended-latest'],   // includes React Compiler diagnostics
  {
    settings: { react: { version: 'detect' } },
    rules: {
      'react/react-in-jsx-scope': 'off',
      'no-restricted-imports': ['error', {
        patterns: [{ group: ['@/features/*/*'], message: 'Import the feature root.' }],
      }],
    },
  },
);
```

The `react-hooks` v6 rules report where React Compiler bailed out. Those reports are the
useful ones — a bail-out usually means the code mutates something it shouldn't, which is a
real bug waiting to happen, not just a missed optimization.

### `package.json` scripts

```json
{
  "scripts": {
    "dev": "vite",
    "dev:mock": "vite --mode mock",
    "build": "tsc -b && vite build",
    "preview": "vite preview",
    "docker:dev": "docker compose up --build",
    "docker:prod": "docker compose -f docker-compose.prod.yml up --build",
    "test": "vitest",
    "test:e2e": "playwright test",
    "lint": "eslint .",
    "typecheck": "tsc --noEmit",
    "format": "prettier --write ."
  }
}
```

`build` runs `tsc -b` first because Vite strips types without checking them — without
this step a type error ships.

## Adding as you grow

| Need | Package |
|---|---|
| Lists over ~500 rows | `@tanstack/react-virtual` |
| Complex tables (sort/group/pin) | `@tanstack/react-table` |
| Charts | `recharts` (or `visx` for custom) |
| Animation | `motion` |
| Accessible primitives without shadcn | `radix-ui` |
| Dates | `date-fns` (tree-shakes; avoid moment) |
| i18n | `i18next` + `react-i18next` |
| Error tracking | `@sentry/react` |
| Bundle inspection | `rollup-plugin-visualizer` |

Add these when a real need appears. Every dependency is a thing to upgrade, audit, and
eventually remove.
