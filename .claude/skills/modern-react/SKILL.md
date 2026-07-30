---
name: modern-react
description: Build and evolve React 19 frontends the modern way — architecture, folder layout, library choices (Vite, TanStack Query, React Router, Tailwind, react-hook-form + zod, React Compiler), component/state/data patterns, and the three mandatory run modes (local with mocks, local with a real backend via Docker, production via Docker) including Dockerfiles, nginx config, and env files. Use this skill whenever the user scaffolds a new React or frontend app, adds a page/route/component/feature to an existing React codebase, asks how to structure, refactor, or modernize React code, chooses frontend libraries, or sets up run/Docker/env configuration for a frontend — even when they only say "frontend", "UI", "SPA", "component", "hook", "JSX/TSX", or name a file like `App.tsx`, and even if they never say the word "React".
---

# Modern React Development

This skill defines how a React frontend should be built, structured, run, and changed
over time. Follow it when creating a new app and when touching an existing one — the
same rules apply, they just get applied incrementally to existing code.

Two things matter most and are easy to get wrong, so start there:

1. **Every app ships three run modes** (mocks / real backend via Docker / production
   via Docker). This is not optional infrastructure polish — it is what lets frontend
   work continue when the backend is down, unfinished, or unreachable, and it is what
   makes "works on my machine" impossible. See [Three run modes](#three-run-modes).
2. **The folder structure is by feature, not by file type.** Code that changes together
   lives together. See [Architecture](#architecture).

## Non-negotiables

These are the defaults. Deviating is allowed but should be a deliberate, stated choice.

- **TypeScript**, always. No `.jsx` files, no `PropTypes`.
- **Function components + hooks.** Classes, `forwardRef`, HOC wrappers are legacy.
- **React Compiler enabled.** Then stop hand-writing `useMemo` / `useCallback` / `memo` —
  the compiler does it, and manual memoization becomes noise that hides the real hot spots.
- **No data fetching in `useEffect`.** Server state belongs in TanStack Query (or a
  framework loader). `useEffect` is only for synchronizing with things outside React.
- **Server state is not app state.** Never copy query results into a global store.
- **URL is state.** Filters, tabs, pagination, selected id → search params, not `useState`.
- **Absolute imports** via `@/` alias. Relative `../../..` chains signal a misplaced file.

## The stack

| Concern | Default | Reach for instead when |
|---|---|---|
| Build tool | **Vite** | SSR/SEO/RSC needed → Next.js (App Router) |
| Language | **TypeScript** (strict) | — |
| Routing | **React Router** (data mode, v7+) | Using Next.js — its router instead |
| Server state | **TanStack Query** | — |
| Client state | `useState` → URL → Context → **Zustand** | Huge team codebase with existing Redux |
| Forms | **react-hook-form** + **zod** | Trivial 1-field form → plain state |
| Styling | **Tailwind CSS v4** | Design system exists → CSS Modules |
| Components | **shadcn/ui** (copied in, not a dep) | — |
| HTTP | thin `fetch` wrapper in `shared/api` | Interceptor-heavy needs → `ky`/`axios` |
| Mocking | **MSW** (Mock Service Worker) | — |
| Unit/int tests | **Vitest** + Testing Library | — |
| E2E | **Playwright** | — |
| Lint/format | **ESLint flat config** + `eslint-plugin-react-hooks` v6, **Prettier** | Monorepo speed → Biome |
| Long lists | `@tanstack/react-virtual` | — |
| Dates | `date-fns` | — |

Read `references/libraries.md` for install commands, config snippets, and the reasoning
behind each choice.

## Architecture

```
src/
  main.tsx                 # entry: providers, router mount
  app/
    providers.tsx          # QueryClient, theme, error boundary — composed once
    router.tsx             # route table
    layouts/               # RootLayout, AuthLayout — shells with <Outlet/>
  features/                # the app's actual substance
    orders/
      api.ts               # query/mutation hooks for this feature only
      model.ts             # zod schemas + inferred types
      OrdersPage.tsx       # route-level component
      OrderCard.tsx        # feature-local components
      useOrderFilters.ts   # feature-local hooks
      index.ts             # public surface — the only thing others import
  shared/
    ui/                    # Button, Input, Dialog — no business knowledge
    api/                   # http client, error normalization
    lib/                   # formatters, guards, generic hooks
    config.ts              # typed runtime config (see run modes)
  mocks/                   # MSW handlers + fixtures, mock mode only
```

**Dependency direction is one-way:** `app` → `features` → `shared`. A feature never
imports from another feature's internals. If two features need the same thing, it moves
to `shared/`, or one of them exposes it through its `index.ts`.

This matters because it's what keeps a growing app deletable: removing `features/orders/`
should never break `features/billing/`. When you catch yourself importing
`../../billing/OrderTotal`, that's the signal to lift the shared piece into `shared/ui`.

Full walkthrough, including where to put cross-feature composition:
`references/architecture.md`.

## Three run modes

Every project must support exactly these three, with these exact script names, so that
any developer on any project of ours can start working without reading a wiki.

| Mode | Command | Backend | Use it for |
|---|---|---|---|
| **Mock** | `npm run dev:mock` | MSW in the browser, no network | UI work, offline, API not built yet, deterministic demos |
| **Local** | `npm run docker:dev` | Real backend + DB in Docker Compose, HMR kept | Integration, debugging real payloads, reproducing bugs |
| **Prod** | `npm run docker:prod` | Built static bundle behind nginx | Verifying the actual artifact before it ships |

Why all three: mock mode keeps the frontend unblocked and its tests fast and stable;
local mode is the only honest check that the contract matches reality; prod mode catches
the class of bugs that only exist in a real build (env inlining, base paths, SPA
fallback, chunking, CSP) — the bugs that otherwise get discovered in production.

**The critical detail: production env vars are read at runtime, not build time.**
Vite inlines `import.meta.env` into the bundle at build, so a bare Vite setup forces one
image per environment. Instead the prod image writes `/config.js` from container env at
startup, and `shared/config.ts` reads `window.__APP_CONFIG__` first, falling back to
`import.meta.env` for dev. One image then runs in staging and production unchanged.

Env files:

| File | Committed | Purpose |
|---|---|---|
| `.env` | yes | shared defaults for every mode |
| `.env.mock` | yes | `VITE_API_MODE=mock` |
| `.env.development` | yes | dev defaults, `VITE_API_URL=/api` through the Vite proxy |
| `.env.production` | yes | build-time defaults; real values come from container env |
| `.env.local` | **no** | personal overrides, gitignored |
| `.env.docker` | **no** | Compose values (DB password, backend image tag), gitignored |
| `.env.docker.example` | yes | template for the above |

Never put a secret in any `VITE_*` variable — everything prefixed `VITE_` is shipped to
the browser in plain text.

Working templates for `Dockerfile`, `Dockerfile.dev`, `docker-compose.yml`,
`docker-compose.prod.yml`, `nginx.conf`, `entrypoint.sh`, and all env files are in
`assets/`. Copy them in and adjust names; don't rewrite them from scratch. Detailed
explanation of how the three modes wire together: `references/run-modes.md`.

## How to add things

**A new page/route:** create `features/<name>/<Name>Page.tsx`, register it in
`app/router.tsx` under the right layout, add the data hooks in `features/<name>/api.ts`.
Don't put fetch logic in the page component itself.

**A new component:** start it inside the feature that uses it. Move it to `shared/ui`
only on the second consumer — premature sharing produces components with five boolean
props that fit nobody.

**A new API call:** add the zod schema to `model.ts`, then the hook to `api.ts`:

```ts
export function useOrders(status?: string) {
  return useQuery({
    queryKey: ['orders', { status }],
    queryFn: () => http.get('/orders', { params: { status } }).then(orderList.parse),
  });
}
```

Parsing responses with zod at the boundary is what keeps `any` from leaking inward, and
it turns a backend contract change into a loud, localized error instead of a mystery
crash three components deep. Then add the matching MSW handler in `mocks/` **in the same
change** — a mock that lags behind the real API is worse than no mock.

**A new form:** `react-hook-form` + `zodResolver`, sharing the same zod schema used for
the response type where the shapes overlap.

**Global state:** don't, until you've ruled out local state, the URL, and the query
cache. Most "we need a store" moments are actually server state in disguise.

Concrete end-to-end examples: `references/patterns.md`.

## How to change existing code

Most work is modification, not greenfield, so treat this as the main path.

- **Match what's there before improving it.** A file half-migrated to a new pattern is
  worse than one consistently using the old one. Convert a whole file or feature, or
  leave it.
- **Refactor in a separate change from behavior.** Mixing them makes review impossible
  and bisecting worse.
- **Migrate at the boundary you're already touching.** Rewriting an untouched module to
  the new style is unpaid risk. Rewriting the module you're editing anyway is cheap.
- **Deleting is a feature.** Dead exports, unused props, a `useMemo` the compiler now
  handles, an abstraction with one caller — remove them as you pass by.
- **When a component crosses ~150 lines or grows a third `useState`,** split it: extract
  a hook for the logic, or a child for a self-contained piece of UI.
- **Behavior change → test.** Bug fix gets a regression test; new branch gets a case.

Migration recipes for legacy React (class components, `forwardRef`, effect-based
fetching, prop drilling) are in `references/evolution.md`.

## Anti-patterns worth naming

| Smell | Do this instead |
|---|---|
| `useEffect` + `fetch` + 3 `useState` | `useQuery` |
| Query result copied into Zustand/Redux | read from the query cache |
| Filter state in `useState`, lost on reload | `useSearchParams` |
| `useMemo` on every line "for performance" | React Compiler; measure before adding any |
| `any` on an API response | zod schema at the boundary |
| `components/`, `hooks/`, `utils/` as the top level | feature folders |
| One `AppContext` holding everything | scoped contexts, or Zustand |
| Prop drilling 4+ levels | composition via `children`, or context |
| Business logic inside JSX | extract to a hook or plain function |
| Mocks maintained separately from the API layer | update MSW handler in the same change |

## References

Load these as needed rather than upfront:

- `references/architecture.md` — folder rules, layering, feature boundaries, examples
- `references/libraries.md` — install commands, configs, why each library
- `references/patterns.md` — components, state, data, forms, effects, refs, testing
- `references/run-modes.md` — the three modes in depth, Docker, nginx, runtime config
- `references/evolution.md` — modernizing legacy React, migration order, review checklist
- `assets/` — copy-ready Dockerfiles, compose files, nginx config, env templates
