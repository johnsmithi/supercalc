// Package config reads every setting once, at startup, in one place. Scattered
// os.Getenv calls mean a typo surfaces as a runtime nil hours later.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
)

// Mode names match the Makefile states exactly, so one vocabulary describes how
// the system runs everywhere: `make backend local` sets APP_MODE=local.
type Mode string

const (
	// ModeLocal runs on the host with in-memory repositories: no database, no
	// collector, nothing external.
	ModeLocal Mode = "local"
	// ModeDev runs against real dependencies, normally in Docker Compose.
	ModeDev Mode = "dev"
	// ModeProd is the deployed artifact.
	ModeProd Mode = "prod"
)

type Config struct {
	AppMode      Mode
	HTTPAddr     string
	LogLevel     slog.Level
	DatabaseURL  string
	OTLPEndpoint string
	SampleRatio  float64
	CORSOrigin   string
	// InstanceID distinguishes one replica from another behind the load
	// balancer. Docker sets HOSTNAME to the container id, which is exactly the
	// identity we want; os.Hostname() covers a host run.
	InstanceID string
}

// Load returns the configuration or every problem with it at once.
//
// Errors are accumulated rather than returned on the first failure, so a fresh
// deployment reports all missing variables in one go instead of one per restart.
func Load() (Config, error) {
	var errs []error

	cfg := Config{
		AppMode:      Mode(get("APP_MODE", string(ModeDev))),
		HTTPAddr:     get("HTTP_ADDR", ":8080"),
		OTLPEndpoint: os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
		// Only needed when the browser talks to the API on another origin —
		// i.e. Vite on the host. Behind the Vite proxy or the nginx edge both
		// sides share an origin and this stays empty.
		CORSOrigin: os.Getenv("CORS_ALLOW_ORIGIN"),
		InstanceID: instanceID(),
	}

	level, err := parseLevel(get("LOG_LEVEL", "info"))
	if err != nil {
		errs = append(errs, err)
	}
	cfg.LogLevel = level

	ratio, err := strconv.ParseFloat(get("OTEL_TRACE_SAMPLE_RATIO", "1.0"), 64)
	switch {
	case err != nil:
		errs = append(errs, fmt.Errorf("OTEL_TRACE_SAMPLE_RATIO: %w", err))
	case ratio < 0 || ratio > 1:
		errs = append(errs, fmt.Errorf("OTEL_TRACE_SAMPLE_RATIO %v: must be between 0 and 1", ratio))
	default:
		cfg.SampleRatio = ratio
	}

	switch cfg.AppMode {
	case ModeLocal:
		// No database by design: local mode runs on in-memory repositories.
	case ModeDev, ModeProd:
		cfg.DatabaseURL = os.Getenv("DATABASE_URL")
		if cfg.DatabaseURL == "" {
			errs = append(errs, errors.New("DATABASE_URL is required unless APP_MODE=local"))
		}
	default:
		errs = append(errs, fmt.Errorf("APP_MODE %q: must be local, dev or prod", cfg.AppMode))
	}

	return cfg, errors.Join(errs...)
}

// instanceID never fails: an unnamed replica is worth less than a named one,
// but not worth refusing to start over.
func instanceID() string {
	if v := os.Getenv("HOSTNAME"); v != "" {
		return v
	}
	if name, err := os.Hostname(); err == nil && name != "" {
		return name
	}
	return "unknown"
}

func get(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func parseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("LOG_LEVEL %q: must be debug, info, warn or error", s)
	}
}
