# Testing

## The shape

| Layer | How it's tested | Dependencies |
|---|---|---|
| `domain` | plain table tests | none |
| `usecase` | table tests with `adapter/inmem` fakes | none |
| `adapter/http` | `httptest` against the real router, fake repos | none |
| `adapter/postgres` | integration tests, `testcontainers-go` | Docker |
| whole service | a few smoke tests against mode 3 | Docker |

Everything except the repository layer runs with no Docker and no network, which is what
keeps `make test` under a few seconds. Repository tests are tagged `integration` and run
separately.

## Table-driven, always

```go
func TestOrder_Cancel(t *testing.T) {
	tests := map[string]struct {
		status  domain.Status
		want    domain.Status
		wantErr error
	}{
		"pending cancels":       {domain.StatusPending, domain.StatusCancelled, nil},
		"paid cannot cancel":    {domain.StatusPaid, domain.StatusPaid, domain.ErrCannotCancelPaid},
		"cancelled is conflict": {domain.StatusCancelled, domain.StatusCancelled, domain.ErrAlreadyCancelled},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			o := &domain.Order{ID: "o1", Status: tc.status}
			err := o.Cancel()

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if o.Status != tc.want {
				t.Errorf("status = %q, want %q", o.Status, tc.want)
			}
		})
	}
}
```

A map rather than a slice: the name is the key, so there's no `name` field to keep in sync,
and Go's random map order surfaces tests that accidentally depend on each other.

Compare errors with `errors.Is`, never by string. A test asserting on message text breaks
the moment someone adds context to a wrapped error — which is exactly the change you want
people to make freely.

## Fakes, not generated mocks

The fake is `adapter/inmem` — the same code that powers mock run mode, so it gets
exercised constantly and can't rot:

```go
func TestService_Cancel(t *testing.T) {
	repo := inmem.NewOrderRepository([]domain.Order{{ID: "o1", Status: domain.StatusPending}})
	svc := order.NewService(repo, inmem.TxManager{}, slog.New(slog.DiscardHandler))

	got, err := svc.Cancel(t.Context(), "o1")
	if err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if got.Status != domain.StatusCancelled {
		t.Errorf("status = %q, want cancelled", got.Status)
	}
}
```

`t.Context()` (Go 1.24+) is cancelled automatically when the test ends, so a leaked
goroutine fails the test instead of lingering.

Generated mocks earn their place only for wide interfaces where call-order assertions
matter. For a three-method port, a hand-written fake is shorter than the mock setup and
readable in review. When a test needs a specific failure, embed the fake and override one
method:

```go
type failingRepo struct{ order.Repository }

func (failingRepo) Save(context.Context, *domain.Order) error {
	return errors.New("db is down")
}
```

## HTTP tests

Exercise the real router, not the handler function — routing, middleware and error mapping
are where most handler bugs actually live:

```go
func TestCancelOrder_Conflict(t *testing.T) {
	repo := inmem.NewOrderRepository([]domain.Order{{ID: "o1", Status: domain.StatusPaid}})
	srv := httptest.NewServer(httpadapter.NewRouter(
		order.NewService(repo, inmem.TxManager{}, slog.New(slog.DiscardHandler)),
		slog.New(slog.DiscardHandler),
	))
	t.Cleanup(srv.Close)

	res, err := srv.Client().Post(srv.URL+"/api/orders/o1/cancel", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", res.StatusCode)
	}
}
```

## Repository tests with testcontainers

```go
//go:build integration

func TestOrderRepository(t *testing.T) {
	ctx := t.Context()

	pg, err := postgrestc.Run(ctx, "postgres:16-alpine",
		postgrestc.WithDatabase("test"),
		postgrestc.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pg.Terminate(context.Background()) })

	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate.Up(dsn); err != nil {   // the same migration path as production
		t.Fatal(err)
	}
	// ... exercise the repository against the real schema
}
```

Running the real migrations here is the point: it tests the schema and the queries
together, which is the pair that in-memory fakes can never check.

Share one container across a package with `TestMain` when startup time hurts — but reset
state between tests (`TRUNCATE ... RESTART IDENTITY CASCADE`), never reuse rows.

## Concurrency tests

`testing/synctest` (stable in Go 1.25) runs a goroutine bubble with a fake clock, so code
that waits on timers is tested instantly and deterministically:

```go
func TestRetry_Backoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		err := retry.Do(t.Context(), 3, 100*time.Millisecond, alwaysFails)

		if err == nil {
			t.Fatal("want error")
		}
		if got := time.Since(start); got != 300*time.Millisecond {
			t.Errorf("elapsed = %v, want 300ms", got)
		}
	})
}
```

That test takes microseconds and never flakes. The alternative — real `time.Sleep` — is
slow and flaky on loaded CI, which is why sleep-based tests get deleted rather than fixed.

Everything runs with `-race` in CI. A data race that only shows up under production load
is the most expensive class of Go bug, and the detector finds most of them for free.

## Conventions

- **Test behavior through the exported API.** `package order_test` (external test package)
  keeps you honest about what's actually public.
- **`go-cmp` for structs**, with `cmpopts.IgnoreFields` for timestamps and generated IDs.
  `reflect.DeepEqual` gives an unreadable dump on failure.
- **`t.Parallel()` in subtests** unless they share mutable state.
- **Failure messages state got and want**: `t.Errorf("status = %q, want %q", got, want)`.
- **No assertion library in new code.** `if got != want { t.Errorf(...) }` needs no
  vocabulary and prints exactly what happened.
- **Golden files** for large JSON responses, regenerated behind a `-update` flag.
- **`-count=1`** in `make test` so a stale cache can't report a pass.
