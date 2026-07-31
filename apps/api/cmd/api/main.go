// Command api is the SuperCalc HTTP service.
//
// This file is the only place that knows about every layer: it reads config,
// builds the dependencies for the selected run mode, and wires them together.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	nethttp "net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	httpapi "github.com/supercalc/api/internal/adapter/http"
	"github.com/supercalc/api/internal/adapter/inmem"
	pgadapter "github.com/supercalc/api/internal/adapter/postgres"
	"github.com/supercalc/api/internal/infra/config"
	"github.com/supercalc/api/internal/infra/migrate"
	"github.com/supercalc/api/internal/infra/observability"
	pginfra "github.com/supercalc/api/internal/infra/postgres"
	"github.com/supercalc/api/internal/usecase/calc"
)

const serviceName = "supercalc-api"

// Set via -ldflags at build time; reported by /healthz so you can tell what is
// actually deployed.
var (
	version = "dev"
	commit  = "unknown"
)

// probe makes the binary able to check its own liveness, which is the only way
// to have a HEALTHCHECK in the production image: distroless has no shell and no
// curl, so nothing else is available to probe with.
var probe = flag.Bool("healthcheck", false, "probe the local /healthz and exit 0 or 1")

func main() {
	flag.Parse()
	if *probe {
		os.Exit(healthcheck())
	}

	// run returns an error so deferred cleanup actually executes — os.Exit in
	// main would skip every defer, including the telemetry flush.
	if err := run(); err != nil {
		slog.Error("startup failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err // every problem at once, before any port is opened
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	obs, shutdownObs, err := observability.Setup(ctx, observability.Config{
		ServiceName:  serviceName,
		InstanceID:   cfg.InstanceID,
		Version:      version,
		Environment:  string(cfg.AppMode),
		OTLPEndpoint: cfg.OTLPEndpoint,
		SampleRatio:  cfg.SampleRatio,
	})
	if err != nil {
		return err
	}
	defer func() {
		// Its own context: ctx is already cancelled during shutdown, and
		// flushing the last batch needs a live one. That batch is usually the
		// one describing whatever went wrong.
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdownObs(flushCtx); err != nil {
			slog.Warn("otel shutdown", "err", err)
		}
	}()

	log := observability.NewLogger(cfg.LogLevel, obs.Logs, serviceName)
	slog.SetDefault(log)

	httpObs, err := observability.NewHTTP(obs.Meter)
	if err != nil {
		return fmt.Errorf("http metrics: %w", err)
	}
	events, err := observability.NewEvents(obs.Meter, log)
	if err != nil {
		return fmt.Errorf("event metrics: %w", err)
	}

	var (
		repo  calc.Repository
		ready func(context.Context) error
	)

	// The only switch on run mode in the whole codebase. If this appears
	// anywhere else, a layer has learned something it should not know.
	switch cfg.AppMode {
	case config.ModeLocal:
		log.Warn("running on in-memory repositories; no database",
			"demo_session", inmem.DemoSessionID)
		repo = inmem.NewRepository(inmem.Seed())
		ready = func(context.Context) error { return nil }

	default:
		pool, err := pginfra.NewPool(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()

		if err := pginfra.RegisterPoolMetrics(obs.Meter, pool); err != nil {
			return fmt.Errorf("pool metrics: %w", err)
		}
		// Safe from every replica: golang-migrate takes a Postgres advisory
		// lock, so concurrent starters serialize and one migrates.
		if err := migrate.Up(cfg.DatabaseURL); err != nil {
			return err
		}
		repo = pgadapter.NewRepository(pool)
		ready = pool.Ping
	}

	svc := calc.NewService(repo, events, obs.Tracer, log)

	router := httpapi.NewRouter(httpapi.RouterConfig{
		Service:    svc,
		Starter:    svc,
		Obs:        httpObs,
		Log:        log,
		Version:    version,
		InstanceID: cfg.InstanceID,
		CORSOrigin: cfg.CORSOrigin,
		Ready:      ready,
	})

	srv := &nethttp.Server{
		Addr:    cfg.HTTPAddr,
		Handler: router,
		// Without this a slowloris client can hold connections open forever.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Info("starting",
		"addr", cfg.HTTPAddr, "mode", cfg.AppMode,
		"version", version, "commit", commit, "instance", cfg.InstanceID,
		"otlp", cfg.OTLPEndpoint != "")

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		if err := srv.ListenAndServe(); !errors.Is(err, nethttp.ErrServerClosed) {
			return fmt.Errorf("listen: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		<-gctx.Done()
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	})

	return g.Wait()
}

// healthcheck asks the already-running process on this container's port whether
// it is serving, and reports the answer as an exit code.
//
// Deliberately not starting anything: the first version of the HEALTHCHECK ran
// the binary with an argument it ignored, so every probe tried to bind the port
// a second time, failed with "address already in use", and marked a perfectly
// healthy container unhealthy — which kept the edge proxy from ever starting.
func healthcheck() int {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "healthcheck: bad HTTP_ADDR %q: %v\n", addr, err)
		return 1
	}
	// The server binds every interface; the probe has to name one.
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}

	url := "http://" + net.JoinHostPort(host, port) + "/healthz"
	client := &nethttp.Client{Timeout: 2 * time.Second}

	res, err := client.Get(url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "healthcheck: %v\n", err)
		return 1
	}
	defer res.Body.Close()

	if res.StatusCode != nethttp.StatusOK {
		fmt.Fprintf(os.Stderr, "healthcheck: %s returned %d\n", url, res.StatusCode)
		return 1
	}
	return 0
}
