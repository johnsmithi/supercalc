# Architecture

## Full layout

```
project/
  docker/
    Dockerfile              # production image (multi-stage → nginx)
    Dockerfile.dev          # dev image with HMR
    nginx.conf              # SPA fallback, gzip, cache headers, security headers
    entrypoint.sh           # writes /config.js from container env at startup
    config.template.js      # envsubst source for the above
  docker-compose.yml        # local: frontend + backend + db
  docker-compose.prod.yml   # production-like: built image behind nginx
  .env .env.mock .env.development .env.production .env.docker.example
  public/
    config.js               # dev placeholder for window.__APP_CONFIG__
  src/
    main.tsx
    app/
      providers.tsx
      router.tsx
      layouts/
        RootLayout.tsx
        AuthLayout.tsx
    features/
      <feature>/
        api.ts
        model.ts
        <Feature>Page.tsx
        components/
        hooks/
        index.ts
    shared/
      ui/
      api/
        http.ts
        errors.ts
      lib/
      config.ts
      types.ts
    mocks/
      browser.ts
      server.ts
      handlers/
        orders.ts
      fixtures/
  tests/
    e2e/
```

## The three layers

**`app/`** — composition root. Providers, routing, layouts. Knows about every feature;
no feature knows about it. This is the only place allowed to import many features at once.

**`features/`** — one folder per business capability (`orders`, `billing`, `auth`), not
per page. A feature owns its data access, its types, its components, its hooks.

**`shared/`** — everything with zero business knowledge. A `Button` in `shared/ui` must
be usable in a completely different product. The moment it knows what an order is, it
belongs in a feature.

Dependency rule: `app → features → shared`. Nothing points back up, and features don't
point sideways.

## Feature boundaries

Each feature exposes a public surface through `index.ts`:

```ts
// features/orders/index.ts
export { OrdersPage } from './OrdersPage';
export { useOrders } from './api';
export type { Order } from './model';
```

Everything else is private. Enforce it with an ESLint rule so it doesn't rot:

```js
// eslint.config.js
{
  rules: {
    'no-restricted-imports': ['error', {
      patterns: [{
        group: ['@/features/*/*'],
        message: 'Import from the feature root (@/features/x), not its internals.',
      }],
    }],
  },
}
```

The payoff is deletability. If `features/promo/` can be removed without touching anything
outside `app/router.tsx`, the boundary is real. If it can't, the boundary was decorative.

## When two features need each other

Three options, in order of preference:

1. **Lift the shared piece down into `shared/`** if it's generic (a money formatter, a
   `<StatusBadge/>`).
2. **Compose in `app/`** — the page that needs both pulls `OrderList` from one feature
   and `BillingSummary` from another and arranges them. Neither feature learns about the
   other.
3. **Export it from `index.ts`** and let the other feature import the feature root. Use
   this when there's a genuine domain dependency (`billing` legitimately needs
   `Order`), and accept that these two now ship together.

What to avoid: a `common/` or `core/` folder that becomes a junk drawer. If something in
`shared/` imports from `features/`, the layering is already broken.

## Routing and layouts

Layouts are shells with an `<Outlet/>`, and they nest:

```tsx
// app/router.tsx
export const router = createBrowserRouter([
  {
    element: <RootLayout />,           // sidebar + header
    errorElement: <ErrorPage />,
    children: [
      { index: true, element: <HomePage /> },
      {
        path: 'orders',
        element: <OrdersLayout />,     // feature-level tabs
        children: [
          { index: true, element: <OrdersPage /> },
          { path: ':id', element: <OrderPage /> },
        ],
      },
      { path: 'settings', element: <SettingsPage /> },
    ],
  },
  {
    element: <AuthLayout />,           // centered card, no chrome
    children: [{ path: 'login', element: <LoginPage /> }],
  },
]);
```

Route-level code splitting: `lazy: () => import('@/features/orders')` on heavy routes.
Don't split everything — each split is a network round-trip, and splitting a 3 KB page
costs more than it saves.

## Providers

Compose once, in one file, so the nesting order is visible and reviewable:

```tsx
// app/providers.tsx
export function Providers({ children }: { children: React.ReactNode }) {
  const [queryClient] = useState(() => new QueryClient({
    defaultOptions: {
      queries: { staleTime: 30_000, retry: 1, refetchOnWindowFocus: false },
    },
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

`useState(() => ...)` rather than a module-level client: a module-level instance is shared
across tests and across SSR requests, which leaks state between them.

## Naming

- Components and their files: `PascalCase.tsx` (`OrderCard.tsx`)
- Hooks: `useThing.ts`
- Everything else: `kebab-case.ts` or `camelCase.ts` — pick one per repo and hold it
- Types/interfaces: `PascalCase`, no `I` prefix
- Prefer named exports; default exports make renames invisible in review

## Path alias

```ts
// vite.config.ts
resolve: { alias: { '@': path.resolve(__dirname, './src') } }
```

```json
// tsconfig.json
{ "compilerOptions": { "baseUrl": ".", "paths": { "@/*": ["./src/*"] } } }
```

Relative imports stay legal inside a single feature folder; crossing a folder boundary
uses `@/`.
