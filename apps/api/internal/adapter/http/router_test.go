package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	httpapi "github.com/supercalc/api/internal/adapter/http"
	"github.com/supercalc/api/internal/adapter/inmem"
	"github.com/supercalc/api/internal/infra/observability"
	"github.com/supercalc/api/internal/usecase/calc"
)

// newTestServer builds the real router over in-memory repositories — the same
// code path `make mock-api` runs. Exercising the router rather than the handler
// function is deliberate: routing, middleware and error mapping are where most
// handler bugs actually live.
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()

	obs, shutdown, err := observability.Setup(context.Background(), observability.Config{
		ServiceName: "test", // empty OTLPEndpoint ⇒ no-op providers, no collector
	})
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
		Starter: svc,
		Obs:     httpObs,
		Log:     log,
		Version: "test",
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCalc(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	tests := map[string]struct {
		body       string
		wantStatus int
		wantResult float64
	}{
		"precedence":      {`{"expression":"2+2*2"}`, http.StatusCreated, 6},
		"parentheses":     {`{"expression":"(1+2)*(3+4)"}`, http.StatusCreated, 21},
		"empty":           {`{"expression":""}`, http.StatusBadRequest, 0},
		"malformed expr":  {`{"expression":"1+"}`, http.StatusBadRequest, 0},
		"divide by zero":  {`{"expression":"1/0"}`, http.StatusBadRequest, 0},
		"unknown field":   {`{"expr":"1+1"}`, http.StatusBadRequest, 0},
		"malformed json":  {`{`, http.StatusBadRequest, 0},
		"not an operator": {`{"expression":"os.Exit(1)"}`, http.StatusBadRequest, 0},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			res, err := srv.Client().Post(srv.URL+"/api/calc", "application/json", strings.NewReader(tc.body))
			if err != nil {
				t.Fatalf("POST: %v", err)
			}
			defer res.Body.Close()

			if res.StatusCode != tc.wantStatus {
				body, _ := io.ReadAll(res.Body)
				t.Fatalf("status = %d, want %d (body: %s)", res.StatusCode, tc.wantStatus, body)
			}
			if tc.wantStatus != http.StatusCreated {
				if ct := res.Header.Get("Content-Type"); ct != "application/problem+json" {
					t.Errorf("Content-Type = %q, want application/problem+json", ct)
				}
				return
			}

			var got httpapi.CalculationResponse
			if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got.Result != tc.wantResult {
				t.Errorf("result = %v, want %v", got.Result, tc.wantResult)
			}
		})
	}
}

// The session id is assigned by whichever side sees the request first. A browser
// with nothing in localStorage sends no header and must learn the id from the
// response.
func TestSession_AssignedByServerWhenAbsent(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	res, err := srv.Client().Get(srv.URL + "/api/history")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer res.Body.Close()

	id := res.Header.Get(httpapi.SessionHeader)
	if _, err := uuid.Parse(id); err != nil {
		t.Fatalf("%s = %q, want a UUID", httpapi.SessionHeader, id)
	}
}

func TestSession_ClientIDIsHonoured(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	sessionID := uuid.NewString()

	// Calculate under our own session id...
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/calc", strings.NewReader(`{"expression":"6*7"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(httpapi.SessionHeader, sessionID)

	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	res.Body.Close()

	if got := res.Header.Get(httpapi.SessionHeader); got != sessionID {
		t.Fatalf("echoed session = %q, want %q", got, sessionID)
	}

	// ...and it must come back in that session's history, and only that one.
	hreq, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/history", nil)
	hreq.Header.Set(httpapi.SessionHeader, sessionID)

	hres, err := srv.Client().Do(hreq)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer hres.Body.Close()

	var history httpapi.HistoryResponse
	if err := json.NewDecoder(hres.Body).Decode(&history); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if history.SessionID != sessionID {
		t.Errorf("session_id = %q, want %q", history.SessionID, sessionID)
	}
	if len(history.Items) != 1 {
		t.Fatalf("len(items) = %d, want 1 — history must be scoped to the session", len(history.Items))
	}
	if history.Items[0].Result != 42 {
		t.Errorf("result = %v, want 42", history.Items[0].Result)
	}
}

// A malformed id must not be trusted or echoed back: the server replaces it.
func TestSession_MalformedIDIsReplaced(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/history", nil)
	req.Header.Set(httpapi.SessionHeader, "not-a-uuid")

	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer res.Body.Close()

	got := res.Header.Get(httpapi.SessionHeader)
	if got == "not-a-uuid" {
		t.Fatal("server echoed a malformed session id")
	}
	if _, err := uuid.Parse(got); err != nil {
		t.Fatalf("%s = %q, want a UUID", httpapi.SessionHeader, got)
	}
}

func TestHistory_SeededDemoSession(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/history", nil)
	req.Header.Set(httpapi.SessionHeader, inmem.DemoSessionID)

	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer res.Body.Close()

	var history httpapi.HistoryResponse
	if err := json.NewDecoder(res.Body).Decode(&history); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(history.Items) != 2 {
		t.Fatalf("len(items) = %d, want 2 seeded entries", len(history.Items))
	}
	// Newest first — the fake must order the same way the SQL does, or the UI
	// works in mock mode and is wrong in production.
	if history.Items[0].Expression != "(1+2)*(3+4)" {
		t.Errorf("first item = %q, want the newest entry", history.Items[0].Expression)
	}
}

func TestHealthz(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	res, err := srv.Client().Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
}
