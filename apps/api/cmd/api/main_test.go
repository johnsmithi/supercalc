package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The production image is distroless — no shell, no curl — so this function is
// the container's entire liveness check. When it was missing, the binary treated
// `-healthcheck` as an unknown argument and started a second server, which
// failed to bind, marked every replica unhealthy, and stopped the edge proxy
// from ever starting. Worth a test.
func TestHealthcheck(t *testing.T) {
	tests := map[string]struct {
		handler http.HandlerFunc
		want    int
	}{
		"serving": {
			handler: func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) },
			want:    0,
		},
		"unhealthy status": {
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusServiceUnavailable)
			},
			want: 1,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(tc.handler)
			t.Cleanup(srv.Close)

			// httptest listens on 127.0.0.1:<port>; feed the probe the same
			// shape the container sets in HTTP_ADDR.
			t.Setenv("HTTP_ADDR", srv.Listener.Addr().String())

			if got := healthcheck(); got != tc.want {
				t.Errorf("healthcheck() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestHealthcheck_NothingListening(t *testing.T) {
	// Port 1 needs privileges to bind, so nothing of ours is ever on it.
	t.Setenv("HTTP_ADDR", "127.0.0.1:1")

	if got := healthcheck(); got != 1 {
		t.Errorf("healthcheck() = %d, want 1 when the port is closed", got)
	}
}

// The server binds every interface; the probe has to name one, or it dials a
// wildcard address and the container reports itself unhealthy.
func TestHealthcheck_RewritesWildcardHost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	for _, addr := range []string{":" + port, "0.0.0.0:" + port} {
		t.Run(addr, func(t *testing.T) {
			t.Setenv("HTTP_ADDR", addr)
			if got := healthcheck(); got != 0 {
				t.Errorf("healthcheck() with HTTP_ADDR=%q = %d, want 0", addr, got)
			}
		})
	}
}

func TestHealthcheck_RejectsUnparseableAddress(t *testing.T) {
	t.Setenv("HTTP_ADDR", "not-an-address")

	if got := healthcheck(); got != 1 {
		t.Errorf("healthcheck() = %d, want 1 for a malformed HTTP_ADDR", got)
	}
}
