# Patterns

## Components

A component takes props, holds only the state it alone owns, and returns JSX. Everything
else — fetching, business rules, derived values — lives in hooks or plain functions.

```tsx
type Props = {
  order: Order;
  onCancel: (id: string) => void;
};

export function OrderCard({ order, onCancel }: Props) {
  const [expanded, setExpanded] = useState(false);

  return (
    <article className="rounded-lg border p-4">
      <header className="flex items-center justify-between">
        <h3 className="font-medium">{order.number}</h3>
        <StatusBadge status={order.status} />
      </header>
      <p>{formatMoney(order.total)}</p>
      <button onClick={() => setExpanded((v) => !v)}>
        {expanded ? 'Hide' : 'Details'}
      </button>
      {expanded && <OrderLines lines={order.lines} />}
      {order.status === 'pending' && (
        <button onClick={() => onCancel(order.id)}>Cancel</button>
      )}
    </article>
  );
}
```

Typing props from a DOM element when wrapping one:

```tsx
type ButtonProps = React.ComponentProps<'button'> & { variant?: 'primary' | 'ghost' };

export function Button({ variant = 'primary', className, ...props }: ButtonProps) {
  return <button className={cn(styles[variant], className)} {...props} />;
}
```

`React.ComponentProps` already includes `ref` in React 19 — no `forwardRef`, no
`ComponentPropsWithoutRef` + `ElementRef` dance.

### Split when

- Past ~150 lines
- A chunk of JSX has its own independent state
- The same markup appears twice
- The component name needs "and" to describe it

Don't split just to shorten a file — a component that takes 9 props and is used once was
usually a bad split.

## State: the decision order

1. **`useState` in the component** — covers most cases.
2. **URL search params** — filters, tabs, pagination, sort, selected id. Anything a user
   might reload, bookmark, or share. Reaching for `useState` here is the most common
   state mistake in React apps.
   ```tsx
   const [params, setParams] = useSearchParams();
   const status = params.get('status') ?? 'all';
   ```
3. **Query cache** — anything that came from the server. It already has caching,
   invalidation, and sharing across components.
4. **Context** — values that rarely change and are needed widely: theme, locale, current
   user. Context re-renders every consumer on change, so it's a poor fit for fast-moving
   values.
5. **Zustand** — genuinely global, frequently changing client state (a multi-step wizard
   spanning routes, a canvas editor's tool state).

```ts
// shared/store/ui.ts
export const useUiStore = create<UiState>((set) => ({
  sidebarOpen: true,
  toggleSidebar: () => set((s) => ({ sidebarOpen: !s.sidebarOpen })),
}));
```

Select narrowly at the call site (`useUiStore((s) => s.sidebarOpen)`) so components
re-render only for the slice they use.

## Data fetching

### The HTTP client

```ts
// shared/api/http.ts
import { config } from '@/shared/config';

async function request<T>(path: string, init: RequestInit & { params?: Record<string, unknown> } = {}): Promise<T> {
  const { params, ...rest } = init;
  const url = new URL(`${config.apiUrl}${path}`, window.location.origin);
  for (const [k, v] of Object.entries(params ?? {})) {
    if (v !== undefined && v !== null && v !== '') url.searchParams.set(k, String(v));
  }

  const res = await fetch(url, {
    ...rest,
    credentials: 'include',
    headers: { 'Content-Type': 'application/json', ...rest.headers },
  });

  if (!res.ok) throw await ApiError.fromResponse(res);
  return res.status === 204 ? (undefined as T) : ((await res.json()) as T);
}

export const http = {
  get: <T>(p: string, i?: Parameters<typeof request>[1]) => request<T>(p, { ...i, method: 'GET' }),
  post: <T>(p: string, body?: unknown) => request<T>(p, { method: 'POST', body: JSON.stringify(body) }),
  patch: <T>(p: string, body?: unknown) => request<T>(p, { method: 'PATCH', body: JSON.stringify(body) }),
  delete: <T>(p: string) => request<T>(p, { method: 'DELETE' }),
};
```

### Schema + query hooks

```ts
// features/orders/model.ts
import { z } from 'zod';

export const orderSchema = z.object({
  id: z.string(),
  number: z.string(),
  status: z.enum(['pending', 'paid', 'cancelled']),
  total: z.number(),
  createdAt: z.coerce.date(),
});

export const orderListSchema = z.array(orderSchema);
export type Order = z.infer<typeof orderSchema>;
```

```ts
// features/orders/api.ts
export const orderKeys = {
  all: ['orders'] as const,
  list: (filters: OrderFilters) => [...orderKeys.all, 'list', filters] as const,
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

A `queryKeys` factory per feature prevents the classic bug where one place invalidates
`['orders']` and another cached under `['order-list']`, so the UI silently goes stale.

Parsing with zod at the boundary means a backend field rename fails loudly in one place,
instead of rendering `undefined` somewhere three components away.

### Consuming

```tsx
export function OrdersPage() {
  const [params] = useSearchParams();
  const filters = { status: params.get('status') ?? undefined };
  const { data, isPending, error } = useOrders(filters);
  const cancel = useCancelOrder();

  if (isPending) return <OrdersSkeleton />;
  if (error) return <ErrorState error={error} />;

  return (
    <div className="space-y-3">
      {data.map((o) => (
        <OrderCard key={o.id} order={o} onCancel={(id) => cancel.mutate(id)} />
      ))}
    </div>
  );
}
```

## Forms

```tsx
const schema = z.object({
  email: z.string().email('Invalid email'),
  amount: z.coerce.number().positive('Must be greater than 0'),
});
type Values = z.infer<typeof schema>;

export function PayoutForm({ onDone }: { onDone: () => void }) {
  const { register, handleSubmit, formState: { errors, isSubmitting } } = useForm<Values>({
    resolver: zodResolver(schema),
    defaultValues: { email: '', amount: 0 },
  });
  const createPayout = useCreatePayout();

  return (
    <form
      onSubmit={handleSubmit(async (values) => {
        await createPayout.mutateAsync(values);
        onDone();
      })}
    >
      <Field label="Email" error={errors.email?.message}>
        <input {...register('email')} />
      </Field>
      <Field label="Amount" error={errors.amount?.message}>
        <input type="number" {...register('amount')} />
      </Field>
      <Button disabled={isSubmitting}>Submit</Button>
    </form>
  );
}
```

## Effects

`useEffect` synchronizes React with something outside React. That's the whole job:
subscriptions, timers, observers, imperative browser APIs, non-React widgets.

Not an effect:

| Instead of an effect | Do |
|---|---|
| Deriving state from props/state | compute during render |
| Responding to a click | put it in the handler |
| Fetching data | `useQuery` |
| Resetting state when the id changes | `key={id}` on the component |
| Syncing two pieces of state | delete one, derive it |

```tsx
// ✅ a real effect
useEffect(() => {
  const socket = new WebSocket(config.wsUrl);
  socket.addEventListener('message', onMessage);
  return () => socket.close();
}, [onMessage]);
```

## Refs (React 19)

`ref` is a normal prop:

```tsx
function TextInput({ ref, ...props }: React.ComponentProps<'input'>) {
  return <input ref={ref} {...props} />;
}
```

Ref callbacks can return a cleanup function — which means the old implicit-return
shorthand is now a type error:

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

Exposing an imperative API without `forwardRef`:

```tsx
type PlayerHandle = { play: () => void; reset: () => void };

function Player({ ref, src }: { ref?: React.Ref<PlayerHandle>; src: string }) {
  const el = useRef<HTMLVideoElement>(null);
  useImperativeHandle(ref, () => ({
    play: () => el.current?.play(),
    reset: () => { if (el.current) el.current.currentTime = 0; },
  }), []);
  return <video ref={el} src={src} />;
}
```

## Errors and suspense

Wrap routes in an error boundary and give async islands a suspense fallback. React 19
gives owner stacks in dev, which makes boundary-level errors traceable.

```tsx
<ErrorBoundary FallbackComponent={SectionError} onReset={() => qc.clear()}>
  <Suspense fallback={<Skeleton />}>
    <Reports />
  </Suspense>
</ErrorBoundary>
```

Placement rule: one boundary per independently-recoverable region. A failing chart should
not blank the page.

## Testing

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

Reuse the MSW handlers from `src/mocks/` in tests — one mock definition serving dev,
unit tests, and E2E is what keeps them from drifting apart.

```ts
// tests/setup.ts
import { server } from '@/mocks/server';
beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());
```

`onUnhandledRequest: 'error'` surfaces the request you forgot to mock instead of letting
it silently hang.
