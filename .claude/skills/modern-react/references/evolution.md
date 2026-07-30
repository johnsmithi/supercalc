# Evolving an existing codebase

Greenfield is the rare case. Most work is changing code someone else wrote, often to an
older standard. The goal is a codebase that improves steadily without ever being in a
half-migrated state that's worse than either endpoint.

## Order of operations

Do these in order — each one makes the next safer and cheaper.

1. **Tooling first.** TypeScript strict flags, ESLint flat config, Prettier, CI running
   lint + typecheck + tests. This is where you find out how big the problem actually is,
   and it costs nothing in product risk.
2. **The three run modes.** Docker + env + MSW. Do this early: it's what makes everything
   after it verifiable.
3. **Data layer.** Replace `useEffect` fetching with TanStack Query, one feature at a
   time. Usually the biggest single win — it typically deletes more code than it adds and
   fixes race conditions nobody had reported yet.
4. **Structure.** Move files into feature folders. Mechanical, low-risk, and best done as
   its own commit so review is a diff of paths, not logic.
5. **React 19 idioms.** Drop `forwardRef`, adopt `useActionState` where it fits.
6. **React Compiler.** Enable it, then delete the manual memoization it makes redundant.
7. **UI conventions.** Tailwind/shadcn migration last — highest churn, lowest risk, easy
   to do incrementally screen by screen.

## Migration recipes

### Class component → function

```tsx
// before
class UserPanel extends React.Component {
  state = { open: false };
  componentDidMount() { this.props.load(this.props.id); }
  render() { /* ... */ }
}

// after
function UserPanel({ id }: Props) {
  const [open, setOpen] = useState(false);
  const { data } = useUser(id);      // the lifecycle method usually becomes a query
  // ...
}
```

`componentDidMount` doing a fetch almost never becomes `useEffect` — it becomes a query
hook. Translating it to `useEffect` carries the original race conditions forward.

### Effect fetching → query

```tsx
// before
const [data, setData] = useState(null);
const [loading, setLoading] = useState(true);
const [error, setError] = useState(null);
useEffect(() => {
  setLoading(true);
  fetch(`/api/orders/${id}`)
    .then((r) => r.json())
    .then(setData)
    .catch(setError)
    .finally(() => setLoading(false));
}, [id]);

// after
const { data, isPending, error } = useQuery({
  queryKey: orderKeys.detail(id),
  queryFn: () => http.get(`/orders/${id}`).then(orderSchema.parse),
});
```

Twelve lines to four, plus caching, deduplication, retries, and — importantly — no stale
response from a previous `id` overwriting the current one.

### `forwardRef` → `ref` prop

```tsx
// before
const Input = forwardRef<HTMLInputElement, Props>((props, ref) => <input ref={ref} {...props} />);

// after
function Input({ ref, ...props }: React.ComponentProps<'input'>) {
  return <input ref={ref} {...props} />;
}
```

Codemod for bulk conversion: `npx codemod react/19/remove-forwarded-ref`. Review the
output — codemods handle the common shape, not exotic generic wrappers.

### Global store holding server data

The most valuable refactor in most older codebases. Find the slices that mirror API
responses and delete them; components read from `useQuery` instead. What usually remains
is a small amount of genuinely-client state (UI toggles, wizard progress), which either
fits in Context or a small Zustand store. Whole reducer/saga/thunk layers disappear.

### Prop drilling

Prefer composition before context:

```tsx
// instead of threading `user` through four levels
<Layout sidebar={<UserPanel user={user} />}>
  <Content />
</Layout>
```

Passing elements as props/children means intermediate components stop knowing about data
they don't use. Context is the fallback when the consumer's depth is genuinely unbounded.

### Enabling React Compiler on legacy code

```bash
npx react-compiler-healthcheck
```

It reports what percentage of components the compiler can handle. Bail-outs are almost
always render-phase mutation or conditional hooks — real bugs. Fix those, then remove the
`useMemo`/`useCallback`/`memo` the compiler now covers. Keep manual memoization only where
referential identity is consumed outside React.

## Rules for changing code

- **Consistency beats correctness locally.** A file half-converted to the new pattern is
  harder to read than one consistently using the old one. Finish the file or don't start.
- **One concern per change.** Refactor commits and behavior commits stay separate;
  otherwise review degenerates into guessing and `git bisect` stops helping.
- **Migrate what you're already touching.** Modernizing a module you have no other reason
  to open is risk without a deadline behind it.
- **Delete on the way past.** Unused exports, dead props, one-caller abstractions,
  obsolete memoization. Deleted code has no bugs.
- **Behavior change gets a test.** A bug fix without a regression test invites the bug
  back.
- **Keep mocks in step.** Any change to `api.ts` updates the MSW handler in the same
  change, or mock mode starts lying.

## Review checklist

- [ ] No `useEffect` doing data fetching
- [ ] No server data duplicated into a store or local state
- [ ] Filters/tabs/pagination in the URL, not `useState`
- [ ] API responses validated with zod at the boundary; no `any`
- [ ] MSW handler added/updated alongside the API change
- [ ] No cross-feature imports into another feature's internals
- [ ] Loading and error states handled, not just the happy path
- [ ] Interactive elements reachable by keyboard, with accessible names
- [ ] No new manual `useMemo`/`useCallback` without a measured reason
- [ ] No secrets in `VITE_*` variables
- [ ] All three run modes still work
