package httpapi_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	httpapi "github.com/supercalc/api/internal/adapter/http"
	"github.com/supercalc/api/internal/adapter/inmem"
	"github.com/supercalc/api/internal/domain"
	"github.com/supercalc/api/internal/infra/observability"
	"github.com/supercalc/api/internal/usecase/calc"
)

// countingStarter records how often a request reached the session logic.
type countingStarter struct {
	mu sync.Mutex
	n  int
}

func (c *countingStarter) StartSession(context.Context, domain.Session) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
	return nil
}

func (c *countingStarter) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

func newServerWithStarter(t *testing.T, starter *countingStarter) *httptest.Server {
	t.Helper()

	obs, shutdown, err := observability.Setup(context.Background(), observability.Config{ServiceName: "test"})
	if err != nil {
		t.Fatalf("observability.Setup: %v", err)
	}
	t.Cleanup(func() { _ = shutdown(context.Background()) })

	httpObs, err := observability.NewHTTP(obs.Meter)
	if err != nil {
		t.Fatalf("NewHTTP: %v", err)
	}
	log := slog.New(slog.DiscardHandler)
	events, err := observability.NewEvents(obs.Meter, log)
	if err != nil {
		t.Fatalf("NewEvents: %v", err)
	}

	svc := calc.NewService(inmem.NewRepository(inmem.Seed()), events, obs.Tracer, log)

	srv := httptest.NewServer(httpapi.NewRouter(httpapi.RouterConfig{
		Service: svc,
		Starter: starter,
		Obs:     httpObs,
		Log:     log,
		Version: "test",
		Ready:   func(context.Context) error { return nil },
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Docker probes /healthz every 30 seconds, per replica, forever.
//
// With the session middleware wrapped around the whole mux, each of those
// probes minted a session id, wrote a row and emitted session.started — so the
// sessions table filled with machines and "how many people started using this
// today" counted container health checks instead. Probes must reach no session
// logic at all.
func TestProbes_DoNotStartSessions(t *testing.T) {
	t.Parallel()

	starter := &countingStarter{}
	srv := newServerWithStarter(t, starter)

	for range 5 {
		for _, path := range []string{"/healthz", "/readyz"} {
			res, err := srv.Client().Get(srv.URL + path)
			if err != nil {
				t.Fatalf("GET %s: %v", path, err)
			}
			res.Body.Close()

			if res.StatusCode != http.StatusOK {
				t.Fatalf("GET %s: status = %d, want 200", path, res.StatusCode)
			}
			// A session id on a probe response is the symptom: it means the
			// server minted one for a machine.
			if id := res.Header.Get(httpapi.SessionHeader); id != "" {
				t.Errorf("GET %s returned %s: %q", path, httpapi.SessionHeader, id)
			}
		}
	}

	if got := starter.count(); got != 0 {
		t.Errorf("StartSession called %d times by probes, want 0", got)
	}
}

// The same wiring still has to work for real traffic — a fix that stops probes
// by stopping everything would pass the test above.
func TestProbes_RealRequestsStillStartSessions(t *testing.T) {
	t.Parallel()

	starter := &countingStarter{}
	srv := newServerWithStarter(t, starter)

	res, err := srv.Client().Get(srv.URL + "/api/history")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	res.Body.Close()

	if res.Header.Get(httpapi.SessionHeader) == "" {
		t.Error("a real request came back without a session id")
	}
	if got := starter.count(); got != 1 {
		t.Errorf("StartSession called %d times, want 1", got)
	}
}
