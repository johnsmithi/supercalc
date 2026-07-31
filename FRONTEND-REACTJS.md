# Frontend Engineering Guide

How we build, run, and change React applications. This is the written form of the
`modern-react` skill — the same rules apply to new projects and to changes in existing
ones; in existing code they're applied incrementally rather than all at once.

For day-to-day commands see [README.md](README.md). Backend counterpart:
[BACKEND-GOLANG.md](BACKEND-GOLANG.md) · [OBSERVABILITY.md](OBSERVABILITY.md).

**Contents**

1. [Non-negotiables](#1-non-negotiables)
2. [Stack](#2-stack)
3. [Architecture](#3-architecture)
4. [Three run modes](#4-three-run-modes)
5. [Patterns](#5-patterns)
6. [How to add things](#6-how-to-add-things)
7. [How to change existing code](#7-how-to-change-existing-code)
8. [Anti-patterns](#8-anti-patterns)
9. [Review checklist](#9-review-checklist)

---

## 1. Non-negotiables

These are the defaults. Deviating is allowed, but it should be a deliberate decision that
gets stated in the pull request — not a drift.

- **TypeScript**, always. No `.jsx`, no `PropTypes`.
- **Function components + hooks.** Classes, `forwardRef`, HOC wrappers are legacy.
- **React Compiler enabled.** Then stop hand-writing `useMemo` / `useCallback` / `memo` —
  the compiler handles it, and manual memoization becomes noise that hides real hot spots.
- **No data fetching in `useEffect`.** Server state lives in TanStack Query. `useEffect`
  is only for synchronizing with things outside React.
- **Server state is not app state.** Never copy query results into a global store.
- **URL is state.** Filters, tabs, pagination, selected id → search params.
- **Absolute imports** via the `@/` alias. A `../../..` chain means a file is misplaced.
- **Three run modes** ship with every project (section 4).

---

## 2. Stack

| Concern | Default | Reach for instead when |
|---|---|---|
| Build tool | **Vite** | SSR/SEO/RSC needed → Next.js (App Router) |
| Language | **TypeScript** (strict) | — |
| Routing | **React Router** (data mode, v7+) | on Next.js — its own router |
| Server state | **TanStack Query** | — |
| Client state | `useState` → URL → Context → **Zustand** | large legacy codebase already on Redux |
| Forms | **react-hook-form** + **zod** | single trivial field → plain state |
| Styling | **Tailwind CSS v4** | established design system → CSS Modules |
| Components | **shadcn/ui** (copied in, not a dependency) | — |
| HTTP | thin `fetch` wrapper in `shared/api` | heavy interceptor needs → `ky` / `axios` |
| Mocking | **MSW** | — |
| Unit / integration | **Vitest** + Testing Library | — |
| E2E | **Playwright** | — |
| Lint / format | **ESLint flat config** + `eslint-plugin-react-hooks` v7+, **Prettier** | monorepo speed → Biome |
| Long lists | `@tanstack/react-virtual` | — |
| Dates | `date-fns` | — |

Why these, briefly:

- **Vite** — CRA is discontinued. Next.js only when SSR/SEO/RSC genuinely matter; for an
  authenticated internal app it's overhead.
- **TanStack Query** — caching, deduplication, retries, invalidation, background refetch.
  Hand-rolling that with `useEffect` means reimplementing all of it, badly. It also
  removes the main reason people install a global store.
- **react-hook-form + zod** — uncontrolled inputs mean typing doesn't re-render the form,
  and one zod schema yields both runtime validation and the TypeScript type.
- **Tailwind v4** — zero runtime cost and it survives RSC. Runtime CSS-in-JS is on the way
  out for exactly those reasons.
- **shadcn/ui** — components are copied into `shared/ui`, so they're yours to edit instead
  of fought through prop escape hatches.
- **MSW** — intercepts at the network layer, so the same handlers serve mock dev mode,
  Vitest, and Playwright. Hand-mocking `fetch` produces three mock systems that drift.

Add as you actually need them: `@tanstack/react-table`, `recharts`, `motion`, `radix-ui`,
`i18next`, `@sentry/react`, `rollup-plugin-visualizer`. Every dependency is something to
upgrade, audit, and eventually remove.

### Key configuration

`vite.config.ts` — the proxy is what lets every mode use the same relative `/api` base:

```ts
import react, { reactCompilerPreset } from '@vitejs/plugin-react';
import babel from '@rolldown/plugin-babel';

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), '');
  return {
    plugins: [
      react(),
      // Since @vitejs/plugin-react 6 (Vite 8, rolldown) the React Compiler is a
      // separate babel plugin. The older `react({ babel: { plugins: [...] } })`
      // option no longer exists — needs @rolldown/plugin-babel, @babel/core and
      // babel-plugin-react-compiler installed.
      babel({ presets: [reactCompilerPreset()] }),
      tailwindcss(),
    ],
    resolve: { alias: { '@': path.resolve(import.meta.dirname, './src') } },
    server: {
      host: true,        // required, or Vite is unreachable from Docker
      port: 5173,
      proxy: env.VITE_API_MODE === 'mock' ? undefined : {
        '/api': { target: env.API_PROXY_TARGET ?? 'http://localhost:8080', changeOrigin: true },
      },
    },
    build: { sourcemap: true },
  };
});
```

`tsconfig.json` — `strict`, plus `noUncheckedIndexedAccess`, which catches the single most
common runtime crash in React code: `items[0].name` on an empty array. No `baseUrl`:
TypeScript 6 deprecates it, and with `moduleResolution: "bundler"` the `paths` entries
already resolve relative to the config file.

`eslint.config.js` — flat config with `reactHooks.configs.flat['recommended-latest']` and a
`no-restricted-imports` rule blocking `@/features/*/*`. The plugin still ships
eslintrc-shaped configs at the top level (`reactHooks.configs.recommended`); picking those
in a flat config fails with "plugins must be an object". The React Compiler diagnostics
come with these rules — a bail-out usually means real render-phase mutation, not just a
missed optimization.

---

## 3. Architecture

```
src/
  main.tsx                 # entry: providers + router mount
  app/
    providers.tsx          # QueryClient, theme, error boundary — composed once
    router.tsx             # route table
    layouts/               # RootLayout, AuthLayout — shells with <Outlet/>
  features/                # the app's actual substance
    orders/
      api.ts               # query/mutation hooks for this feature only
      model.ts             # zod schemas + inferred types
      OrdersPage.tsx       # route-level component
      components/          # feature-local components
      hooks/               # feature-local hooks
      index.ts             # public surface — the only thing others may import
  shared/
    ui/                    # Button, Input, Dialog — no business knowledge
    api/                   # http client, error normalization
    lib/                   # formatters, guards, generic hooks
    config.ts              # typed runtime config
  mocks/
    browser.ts server.ts handlers/ fixtures/
```

### Layers

- **`app/`** — composition root. Knows every feature; no feature knows it. The only place
  allowed to import many features at once.
- **`features/`** — one folder per business capability (`orders`, `billing`, `auth`), not
  per page. A feature owns its data access, types, components, hooks.
- **`shared/`** — zero business knowledge. A `Button` here must be usable in a different
  product. The moment it knows what an order is, it belongs to a feature.

Dependency direction is one-way: `app → features → shared`. Nothing points back up,
features don't point sideways.

The payoff is deletability: removing `features/promo/` should break nothing outside
`app/router.tsx`. If it does, the boundary was decorative. When you catch yourself writing
`import { OrderTotal } from '../../billing/OrderTotal'`, that's the signal — either lift
the piece into `shared/`, compose both features in `app/`, or export it properly from
`index.ts` and accept the dependency.

### Routing and layouts

Layouts are shells with an `<Outlet/>`, and they nest:

```tsx
export const router = createBrowserRouter([
  {
    element: <RootLayout />,                    // sidebar + header
    errorElement: <ErrorPage />,
    children: [
      { index: true, element: <HomePage /> },
      {
        path: 'orders',
        element: <OrdersLayout />,              // feature-level tabs
        children: [
          { index: true, element: <OrdersPage /> },
          { path: ':id', element: <OrderPage /> },
        ],
      },
    ],
  },
  { element: <AuthLayout />, children: [{ path: 'login', element: <LoginPage /> }] },
]);
```

Code-split heavy routes with `lazy: () => import('@/features/orders')`. Don't split
everything — each split is a round-trip, and splitting a 3 KB page costs more than it
saves.

### Providers

Composed once, in one file, so the nesting order is reviewable:

```tsx
export function Providers({ children }: { children: React.ReactNode }) {
  const [queryClient] = useState(() => new QueryClient({
    defaultOptions: { queries: { staleTime: 30_000, retry: 1, refetchOnWindowFocus: false } },
  }));
  return (
    <ErrorBoundary FallbackComponent={AppErrorFallback}>
      <QueryClientProvider client={queryClient}>
        <ThemeProvider>{children}</ThemeProvider>
      </QueryClientProvider>
    </ErrorBoundary>
  );
}
```

`useState(() => ...)` rather than a module-level client — a module-level instance leaks
state between tests and between SSR requests.

### Naming

`PascalCase.tsx` for components, `useThing.ts` for hooks, one consistent case for
everything else. Types in `PascalCase`, no `I` prefix. Named exports (default exports make
renames invisible in review).

---

## 4. Three run modes

Every project supports exactly these three, so anyone can start on any project without
reading a wiki. In this monorepo they are driven from the root `Makefile`; the underlying
Vite scripts (`dev`, `dev:mock`, `build`) live in `apps/web/package.json`.

| | Mock | Local | Prod |
|---|---|---|---|
| Command | `make frontend local` | `make all dev` | `make all prod` |
| Vite mode | `mock` | `development` | `production` |
| Backend | MSW service worker | real `api` + DB in Compose | real `api` behind the nginx edge |
| HMR | yes | yes (bind mount) | no |
| Docker | no | yes | yes |
| URL | localhost:5173 | localhost:5173 | localhost:8080 (edge) |
| Answers | "does the UI work?" | "does the contract hold?" | "does the artifact work?" |

Why all three: mock mode means a backend outage or an unbuilt endpoint never blocks
frontend work, and it makes tests deterministic. Local mode is the only place the real
contract is exercised — mocks always drift optimistically. Prod mode catches the bugs that
exist only in a real build: env inlined at build time, base-path mistakes, a missing SPA
fallback so deep links 404, chunk-splitting regressions, CSP failures. Those are invisible
in dev and expensive in production.

### local — no Docker

`.env.mock` sets `VITE_API_MODE=mock`. The worker starts before React renders, behind a
dynamic import — see below for why that alone is not enough to keep MSW out of `dist`:

```ts
// isMockMode = import.meta.env.DEV && import.meta.env.VITE_API_MODE === 'mock'
async function bootstrap() {
  if (isMockMode) {
    const { worker } = await import('@/mocks/browser');
    await worker.start({ onUnhandledRequest: 'warn' });
  }
  createRoot(document.getElementById('root')!).render(
    <StrictMode><Providers><RouterProvider router={router} /></Providers></StrictMode>,
  );
}
void bootstrap();
```

The dynamic import is necessary but **not sufficient**. Rolldown emits the imported module
as a chunk even when the call site is dead code, so MSW (~420 kB) lands in `dist`
unreferenced — served to anyone who guesses the URL, and carried in every image. Keeping it
out for real takes a resolve alias that swaps the module for a stub outside mock mode:

```ts
resolve: {
  alias: {
    ...(mode === 'mock' ? {} : { '@/mocks/browser': '/src/mocks/browser.noop.ts' }),
    '@': path.resolve(import.meta.dirname, './src'),   // the less specific alias comes last
  },
},
```

Measured on this repo: 445 modules → 212, `dist` 3.5 MB → 2.2 MB.

```ts
// src/mocks/handlers/orders.ts
export const orderHandlers = [
  http.get('/api/orders', async ({ request }) => {
    await delay(300);                       // keeps loading states honest
    const status = new URL(request.url).searchParams.get('status');
    return HttpResponse.json(status ? orders.filter((o) => o.status === status) : orders);
  }),
  http.post('/api/orders/:id/cancel', async ({ params }) => {
    const order = orders.find((o) => o.id === params.id);
    if (!order) return HttpResponse.json({ message: 'Not found' }, { status: 404 });
    order.status = 'cancelled';
    return HttpResponse.json(order);
  }),
];
```

Keep handlers for error paths too (401, 500, timeout) — that's how error UI gets built
without asking backend to break something.

**Rule: a change to `features/*/api.ts` and its MSW handler ship in the same commit.** A
drifted mock is worse than no mock, because it produces confident, wrong work.

**A handler records, it does not compute.** When the response depends on business logic —
arithmetic, pricing, eligibility, anything with rules — the mock returns a transcript
captured from the real service, not a reimplementation of it. Reimplementing is how you end
up with two sources of truth for the same rule, in two languages, drifting apart in
different directions. An expression the transcript doesn't cover should say so:

```ts
if (!recorded) {
  return problem(501, 'not recorded',
    `no recorded response for "${expression}". Add it to src/mocks/fixtures/, ` +
    'or run against the real service.');
}
```

That 501 is worth more than a plausible answer: it points at the gap instead of hiding it.
Back the rule with lint — `no-eval`, `no-new-func`, `no-implied-eval` — because the
shortcut always arrives as "just a quick evaluator for the mock".

### dev — with the real backend

Compose starts the database, the `api` service, and the frontend dev server. `./src` is
bind-mounted, so HMR still works. Vite proxies `/api` to `http://api:8080` over the Compose
network, so the browser stays on a single origin and CORS never comes up.

Two details that are easy to get wrong:

- `server.host: true` — otherwise Vite binds to `127.0.0.1` inside the container and the
  published port looks dead from the host.
- `node_modules` is an anonymous volume, so the container's Linux binaries aren't shadowed
  by the host's macOS/Windows ones.

When Docker file-watching is slow (common on macOS), keep `api` and `db` in Docker and run
Vite on the host — same URLs, same proxy, faster reloads. `apps/web/.env.development` points
`API_PROXY_TARGET` at `localhost:8080` for exactly this case; Compose overrides it to
`http://api:8080`.

### prod — the real artifacts

Multi-stage build: Node compiles, nginx serves. The final image has no Node, no
`node_modules`, no source.

**Runtime configuration is the critical part.** Vite inlines `import.meta.env.*` at build
time, which taken literally means one image per environment — defeating the point of
building once and promoting. So the container renders `/config.js` at startup and the app
reads that first:

```js
/* docker/config.template.js */
window.__APP_CONFIG__ = {
  apiUrl: '${API_URL}',
  environment: '${APP_ENV}',
  sentryDsn: '${SENTRY_DSN}',
};
```

```ts
// src/shared/config.ts
const runtime = (window as { __APP_CONFIG__?: Partial<AppConfig> }).__APP_CONFIG__;

export const config: AppConfig = {
  apiUrl: runtime?.apiUrl || import.meta.env.VITE_API_URL || '/api',
  environment: runtime?.environment || import.meta.env.MODE,
  sentryDsn: runtime?.sentryDsn || import.meta.env.VITE_SENTRY_DSN,
};
```

`index.html` loads `/config.js` before the bundle; `public/config.js` holds dev defaults so
the same code path works without Docker. Now one image runs in staging and production, and
what you tested is byte-identical to what you deploy.

The static container's nginx must do three things, each matching a real production failure:

1. `try_files $uri $uri/ /index.html` — without it, reloading `/orders/42` returns 404.
2. `index.html` `no-cache`, hashed assets `immutable, max-age=31536000` — caching
   `index.html` pins users to a stale build after deploy.
3. gzip on text assets — typically a 3–4× transfer reduction.

It does **not** proxy `/api`. Routing, load balancing across API replicas and rate limiting
belong to the edge proxy (`infra/nginx`); defining `/api` in two places would give routing
two sources of truth, and the second one goes stale.

Note an nginx quirk baked into our config: a `location` block with any `add_header` of its
own drops every header inherited from `server`. That's why `security-headers.conf` is
re-included in each such location.

### Env files

| File | Committed | Contents |
|---|---|---|
| `.env` | yes | values identical everywhere |
| `.env.mock` | yes | `VITE_API_MODE=mock` |
| `.env.development` | yes | `VITE_API_URL=/api` via the Vite proxy |
| `.env.production` | yes | build-time fallbacks only |
| `.env.local` | **no** | personal overrides |
| `.env.docker` | **no** | Compose values: DB password, image tags, ports |
| `.env.docker.example` | yes | template for the above |

Vite precedence: `.env` < `.env.[mode]` < `.env.local` < `.env.[mode].local`.

Only `VITE_`-prefixed variables reach the browser — in cleartext, readable in devtools. No
secrets, ever. Anything that must stay secret lives behind the backend.

### CI

```yaml
- run: npm ci
- run: npm run lint
- run: npm run typecheck
- run: npm test -- --run          # MSW handlers, no network
- run: npm run build
- run: docker build -f docker/Dockerfile -t app:${{ github.sha }} .
```

E2E runs against the prod state with a seeded backend — testing the artifact about to ship, not a
dev server that behaves differently.

---

## 5. Patterns

### Components

A component takes props, holds only state it alone owns, returns JSX. Fetching, business
rules, and derived values live in hooks or plain functions.

```tsx
type Props = { order: Order; onCancel: (id: string) => void };

export function OrderCard({ order, onCancel }: Props) {
  const [expanded, setExpanded] = useState(false);
  return (
    <article className="rounded-lg border p-4">
      <header className="flex items-center justify-between">
        <h3 className="font-medium">{order.number}</h3>
        <StatusBadge status={order.status} />
      </header>
      <p>{formatMoney(order.total)}</p>
      <button onClick={() => setExpanded((v) => !v)}>{expanded ? 'Hide' : 'Details'}</button>
      {expanded && <OrderLines lines={order.lines} />}
      {order.status === 'pending' && <button onClick={() => onCancel(order.id)}>Cancel</button>}
    </article>
  );
}
```

Wrapping a DOM element — `React.ComponentProps` already includes `ref` in React 19, so no
`forwardRef` and no `ComponentPropsWithoutRef` + `ElementRef` dance:

```tsx
type ButtonProps = React.ComponentProps<'button'> & { variant?: 'primary' | 'ghost' };

export function Button({ variant = 'primary', className, ...props }: ButtonProps) {
  return <button className={cn(styles[variant], className)} {...props} />;
}
```

Split a component when it passes ~150 lines, when a chunk of JSX has its own independent
state, when the same markup appears twice, or when its name needs "and". Don't split just
to shorten a file — a nine-prop component used once is usually a bad split.

### State — decision order

1. **`useState`** in the component — most cases.
2. **URL search params** — filters, tabs, pagination, sort, selected id. Anything a user
   might reload, bookmark, or share. Using `useState` here is the most common state
   mistake in React apps.
3. **Query cache** — anything from the server.
4. **Context** — rarely-changing, widely-needed values: theme, locale, current user.
   Context re-renders every consumer, so it's a poor fit for fast-moving values.
5. **Zustand** — genuinely global, frequently-changing client state (a wizard spanning
   routes, an editor's tool state). Select narrowly (`useUiStore((s) => s.sidebarOpen)`).

### Data

```ts
// features/orders/model.ts
export const orderSchema = z.object({
  id: z.string(),
  number: z.string(),
  status: z.enum(['pending', 'paid', 'cancelled']),
  total: z.number(),
  createdAt: z.coerce.date(),
});
export type Order = z.infer<typeof orderSchema>;
```

```ts
// features/orders/api.ts
export const orderKeys = {
  all: ['orders'] as const,
  list: (f: OrderFilters) => [...orderKeys.all, 'list', f] as const,
  detail: (id: string) => [...orderKeys.all, 'detail', id] as const,
};

export function useOrders(filters: OrderFilters) {
  return useQuery({
    queryKey: orderKeys.list(filters),
    queryFn: async () => orderListSchema.parse(await http.get('/orders', { params: filters })),
  });
}

export function useCancelOrder() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => http.post(`/orders/${id}/cancel`),
    onSuccess: () => qc.invalidateQueries({ queryKey: orderKeys.all }),
  });
}
```

A key factory per feature prevents the classic bug where one place invalidates `['orders']`
while another cached under `['order-list']`, so the UI silently goes stale.

Parsing with zod at the boundary keeps `any` from leaking inward and turns a backend field
rename into a loud, localized error instead of a mystery crash three components deep.

### Effects

`useEffect` synchronizes React with something outside React — subscriptions, timers,
observers, imperative browser APIs, non-React widgets. That's the whole job.

| Instead of an effect | Do |
|---|---|
| Deriving state from props/state | compute during render |
| Responding to a click | put it in the handler |
| Fetching data | `useQuery` |
| Resetting state when an id changes | `key={id}` on the component |
| Syncing two pieces of state | delete one, derive it |

### Refs (React 19)

`ref` is a normal prop. Ref callbacks may return a cleanup function, which makes the old
implicit-return shorthand a type error:

```tsx
// ❌ returns a value, not a cleanup
<div ref={(el) => (myRef.current = el)} />
// ✅
<div ref={(el) => { myRef.current = el; }} />

// ✅ cleanup
<div ref={(node) => {
  const ro = new ResizeObserver(([e]) => onResize(e.contentRect));
  ro.observe(node);
  return () => ro.disconnect();
}} />
```

`useImperativeHandle` still exists, now without `forwardRef`.

### Errors and Suspense

One boundary per independently-recoverable region — a failing chart should not blank the
page.

```tsx
<ErrorBoundary FallbackComponent={SectionError} onReset={() => qc.clear()}>
  <Suspense fallback={<Skeleton />}><Reports /></Suspense>
</ErrorBoundary>
```

### Testing

Test behavior through the accessibility tree, not implementation:

```tsx
test('cancels a pending order', async () => {
  const user = userEvent.setup();
  render(<OrdersPage />, { wrapper: TestProviders });
  await screen.findByText('ORD-1001');
  await user.click(screen.getByRole('button', { name: /cancel/i }));
  expect(await screen.findByText(/cancelled/i)).toBeInTheDocument();
});
```

Reuse the MSW handlers from `src/mocks/` — one mock definition serving dev, unit tests, and
E2E is what stops them drifting apart. Set `onUnhandledRequest: 'error'` in tests so a
forgotten mock surfaces instead of hanging.

---

## 6. How to add things

**A page/route** — create `features/<name>/<Name>Page.tsx`, register it in
`app/router.tsx` under the right layout, put data hooks in `features/<name>/api.ts`. No
fetch logic in the page component.

**A component** — start it inside the feature that uses it. Move it to `shared/ui` on the
second consumer. Premature sharing produces components with five boolean props that fit
nobody.

**An API call** — zod schema in `model.ts`, hook in `api.ts`, MSW handler in `mocks/`, all
in the same change.

**A form** — `react-hook-form` + `zodResolver`, reusing the response schema where shapes
overlap.

**Global state** — don't, until local state, the URL, and the query cache are ruled out.
Most "we need a store" moments are server state in disguise.

---

## 7. How to change existing code

Most work is modification, not greenfield. The goal is steady improvement without ever
leaving the codebase half-migrated — a state worse than either endpoint.

### Modernization order

Each step makes the next safer and cheaper:

1. **Tooling** — strict TS, ESLint flat config, Prettier, CI running lint + typecheck +
   tests. Zero product risk, and it reveals how big the problem actually is.
2. **The three run modes** — early, because it's what makes everything after it verifiable.
3. **Data layer** — `useEffect` fetching → TanStack Query, one feature at a time. Usually
   the biggest single win; it typically deletes more code than it adds and fixes race
   conditions nobody had reported.
4. **Structure** — move files into feature folders. Mechanical and low-risk; do it as its
   own commit so review is a diff of paths, not logic.
5. **React 19 idioms** — drop `forwardRef`, adopt `useActionState` where it fits.
6. **React Compiler** — enable, then delete the manual memoization it makes redundant.
   `npx react-compiler-healthcheck` reports coverage; bail-outs are usually render-phase
   mutation or conditional hooks, i.e. real bugs.
7. **UI conventions** — Tailwind/shadcn last: highest churn, lowest risk, easy screen by
   screen.

### Migration notes

- **Class → function:** a `componentDidMount` that fetches almost never becomes
  `useEffect` — it becomes a query hook. Translating it literally carries the original
  race conditions forward.
- **Effect fetching → query:** twelve lines become four, plus caching, deduplication,
  retries, and no stale response from a previous `id` overwriting the current one.
- **`forwardRef` → `ref` prop:** `npx codemod react/19/remove-forwarded-ref`, then review —
  codemods handle the common shape, not exotic generic wrappers.
- **Store holding server data:** the most valuable refactor in older codebases. Delete the
  slices that mirror API responses; whole reducer/saga/thunk layers disappear with them.
- **Prop drilling:** prefer composition (`<Layout sidebar={<UserPanel user={user} />}>`)
  before context. Passing elements as props means intermediate components stop knowing
  about data they don't use.

### Rules

- **Consistency beats local correctness.** Finish the file or don't start it.
- **One concern per change.** Refactor commits and behavior commits stay separate, or
  review becomes guesswork and `git bisect` stops helping.
- **Migrate what you're already touching.** Modernizing a module you have no other reason
  to open is risk without a deadline behind it.
- **Delete on the way past.** Unused exports, dead props, one-caller abstractions,
  obsolete memoization. Deleted code has no bugs.
- **Behavior change gets a test.** A fix without a regression test invites the bug back.
- **Keep mocks in step** with `api.ts`, or mock mode starts lying.

---

## 8. Anti-patterns

| Smell | Instead |
|---|---|
| `useEffect` + `fetch` + 3 `useState` | `useQuery` |
| Query result copied into Zustand/Redux | read from the query cache |
| Filter state in `useState`, lost on reload | `useSearchParams` |
| `useMemo` everywhere "for performance" | React Compiler; measure before adding any |
| `any` on an API response | zod schema at the boundary |
| `components/` `hooks/` `utils/` as top level | feature folders |
| One `AppContext` holding everything | scoped contexts, or Zustand |
| Prop drilling 4+ levels | composition via `children`, or context |
| Business logic inside JSX | extract to a hook or plain function |
| Mocks maintained apart from the API layer | same commit as the API change |
| Secrets in `VITE_*` variables | keep them behind the backend |

---

## 9. Review checklist

- [ ] No `useEffect` doing data fetching
- [ ] No server data duplicated into a store or local state
- [ ] Filters / tabs / pagination in the URL, not `useState`
- [ ] API responses validated with zod at the boundary; no `any`
- [ ] MSW handler added or updated alongside the API change
- [ ] No cross-feature imports into another feature's internals
- [ ] Loading and error states handled, not just the happy path
- [ ] Interactive elements keyboard-reachable, with accessible names
- [ ] No new manual `useMemo` / `useCallback` without a measured reason
- [ ] No secrets in `VITE_*` variables
- [ ] All three run modes still work
