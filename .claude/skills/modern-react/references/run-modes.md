# The three run modes

Every project supports exactly these three, under these exact script names.

| | Mock | Local | Prod |
|---|---|---|---|
| Command | `npm run dev:mock` | `npm run docker:dev` | `npm run docker:prod` |
| Vite mode | `mock` | `development` | `production` |
| Backend | MSW service worker | real backend + DB in Compose | real backend (or staging) |
| HMR | yes | yes (bind mount) | no |
| Docker | no | yes | yes |
| URL | `http://localhost:5173` | `http://localhost:5173` | `http://localhost:8080` |
| Answers | "does the UI work?" | "does the contract hold?" | "does the artifact work?" |

Why insist on all three: mock mode means a backend outage or an unbuilt endpoint never
blocks frontend work, and it makes tests deterministic. Local mode is the only place the
real contract is exercised — mocks always drift optimistically. Prod mode catches the bugs
that exist only in a real build: env vars inlined at build time, base-path mistakes, SPA
fallback missing so a deep link 404s, chunk-splitting regressions, CSP failures. Those
bugs are invisible in dev and expensive in production.

## Mode 1 — mock

```bash
npm run dev:mock
```

`.env.mock` sets `VITE_API_MODE=mock`. The worker starts before React renders:

```ts
// src/main.tsx
async function bootstrap() {
  if (import.meta.env.VITE_API_MODE === 'mock') {
    const { worker } = await import('./mocks/browser');
    await worker.start({ onUnhandledRequest: 'warn' });
  }
  createRoot(document.getElementById('root')!).render(
    <StrictMode><Providers><RouterProvider router={router} /></Providers></StrictMode>,
  );
}
bootstrap();
```

The dynamic import is necessary but **not sufficient** to keep MSW out of the production
bundle. Rolldown (Vite 8) emits the imported module as a chunk even when the call site is
dead code, so ~420 kB of MSW lands in `dist` unreferenced. Two things fix it: gate on
`import.meta.env.DEV` (a literal `false` in production, so the call site is statically
removable), and alias the module to a stub outside mock mode:

```ts
resolve: {
  alias: {
    ...(mode === 'mock' ? {} : { '@/mocks/browser': '/src/mocks/browser.noop.ts' }),
    '@': path.resolve(import.meta.dirname, './src'),   // less specific alias comes last
  },
},
```

```ts
// src/mocks/handlers/orders.ts
import { http, HttpResponse, delay } from 'msw';
import { orders } from '../fixtures/orders';

export const orderHandlers = [
  http.get('/api/orders', async ({ request }) => {
    await delay(300);                     // keeps loading states honest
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

Keep handlers for error paths too (401, 500, timeout) — they're how you develop error UI
without asking backend to break something.

**Rule: a change to `features/*/api.ts` and a change to `src/mocks/handlers/` ship in the
same commit.** A mock that has drifted from the real API is worse than no mock, because it
produces confident, wrong work.

## Mode 2 — local with a real backend

```bash
cp .env.docker.example .env.docker
npm run docker:dev
```

Compose starts the database, the backend, and the frontend dev server. The frontend
container bind-mounts `./src`, so editing a file on the host still hot-reloads. Vite
proxies `/api` to `http://backend:8080` over the Compose network, so the browser only ever
talks to one origin and CORS never enters the picture.

Two details that are easy to get wrong:

- `server.host: true` in `vite.config.ts` — otherwise Vite binds to `127.0.0.1` inside the
  container and the port mapping appears dead from the host.
- `node_modules` is an anonymous volume in the compose file, so the container's Linux
  binaries aren't shadowed by the host's macOS/Windows ones.

**Variant, when Docker file-watching is slow (common on macOS):** run only
`docker compose up backend db` and `npm run dev` on the host. Same URLs, same proxy,
faster reloads. Keep this documented so people don't invent their own workaround.

Useful:

```bash
docker compose logs -f frontend
docker compose exec backend sh
docker compose down -v          # -v also wipes the DB volume
```

## Mode 3 — production

```bash
npm run docker:prod
```

Multi-stage build: Node compiles the bundle, nginx serves it. The final image has no
Node, no `node_modules`, no source — a few megabytes, and a much smaller attack surface.

### Runtime configuration

Vite inlines `import.meta.env.*` at build time. Taken literally that means one image per
environment, which defeats the point of building an artifact once and promoting it.

The fix: the container writes `/config.js` at startup from its own environment, and the
app reads that first.

```js
/* docker/config.template.js — envsubst source */
window.__APP_CONFIG__ = {
  apiUrl: '${API_URL}',
  environment: '${APP_ENV}',
  sentryDsn: '${SENTRY_DSN}',
};
```

```sh
# docker/entrypoint.sh
set -e
envsubst < /etc/nginx/config.template.js > /usr/share/nginx/html/config.js
exec nginx -g 'daemon off;'
```

```ts
// src/shared/config.ts
type AppConfig = { apiUrl: string; environment: string; sentryDsn?: string };

const runtime = (window as { __APP_CONFIG__?: Partial<AppConfig> }).__APP_CONFIG__;

export const config: AppConfig = {
  apiUrl: runtime?.apiUrl || import.meta.env.VITE_API_URL || '/api',
  environment: runtime?.environment || import.meta.env.MODE,
  sentryDsn: runtime?.sentryDsn || import.meta.env.VITE_SENTRY_DSN,
};
```

`index.html` loads it before the bundle:

```html
<script src="/config.js"></script>
<script type="module" src="/src/main.tsx"></script>
```

`public/config.js` holds dev defaults so the same code path works without Docker.

Now the same image runs in staging and production with different `API_URL` values, and
what you tested is byte-identical to what you deploy.

### nginx requirements

Three things the config must do, each corresponding to a real production failure:

1. `try_files $uri $uri/ /index.html` — without it, reloading `/orders/42` returns 404.
2. `index.html` served `no-cache`, hashed assets `immutable, max-age=31536000` — the
   opposite (caching `index.html`) pins users to a stale build after deploy.
3. gzip/brotli on text assets — typically a 3–4× transfer reduction.

Plus `X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, and a `/healthz`
endpoint for orchestrator probes.

## Env files

| File | Committed | Contents |
|---|---|---|
| `.env` | yes | `VITE_APP_NAME`, anything identical everywhere |
| `.env.mock` | yes | `VITE_API_MODE=mock` |
| `.env.development` | yes | `VITE_API_MODE=real`, `VITE_API_URL=/api` |
| `.env.production` | yes | build-time fallbacks only |
| `.env.local` | **no** | personal overrides |
| `.env.docker` | **no** | Compose values: DB password, image tags, ports |
| `.env.docker.example` | yes | template with placeholder values |

Precedence in Vite: `.env` < `.env.[mode]` < `.env.local` < `.env.[mode].local`.

Only `VITE_`-prefixed variables reach the browser — and they reach it in cleartext,
readable by anyone with devtools. No API secrets, tokens, or DB credentials, ever. If
something must stay secret, it belongs behind the backend.

## CI expectations

```yaml
- run: npm ci
- run: npm run lint
- run: npm run typecheck
- run: npm test -- --run          # MSW handlers, no network
- run: npm run build
- run: docker build -f docker/Dockerfile -t app:${{ github.sha }} .
```

E2E runs against mode 3 (the real image) with MSW disabled and a seeded backend — testing
the artifact you're about to ship rather than a dev server that behaves differently.
