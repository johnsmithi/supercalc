package config_test

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/supercalc/api/internal/infra/config"
)

// clearEnv blanks everything Load reads, so a test describes the whole
// environment rather than inheriting the developer's shell.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"APP_MODE", "HTTP_ADDR", "LOG_LEVEL", "DATABASE_URL",
		"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_TRACE_SAMPLE_RATIO", "CORS_ALLOW_ORIGIN",
	} {
		t.Setenv(k, "")
	}
}

func TestLoad_Defaults(t *testing.T) {
	clearEnv(t)
	t.Setenv("DATABASE_URL", "postgres://localhost/db")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.AppMode != config.ModeDev {
		t.Errorf("AppMode = %q, want dev", cfg.AppMode)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %v, want info", cfg.LogLevel)
	}
	if cfg.SampleRatio != 1 {
		t.Errorf("SampleRatio = %v, want 1", cfg.SampleRatio)
	}
	if cfg.InstanceID == "" {
		t.Error("InstanceID is empty — replicas would be indistinguishable")
	}
}

// local mode runs on in-memory repositories, so demanding a DSN would make the
// one state that needs no dependencies impossible to start.
func TestLoad_LocalNeedsNoDatabase(t *testing.T) {
	clearEnv(t)
	t.Setenv("APP_MODE", "local")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.DatabaseURL != "" {
		t.Errorf("DatabaseURL = %q, want empty in local mode", cfg.DatabaseURL)
	}
}

func TestLoad_RejectsMissingDatabaseURL(t *testing.T) {
	for _, mode := range []string{"dev", "prod"} {
		t.Run(mode, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("APP_MODE", mode)

			_, err := config.Load()
			if err == nil {
				t.Fatal("want an error when DATABASE_URL is missing")
			}
			if !strings.Contains(err.Error(), "DATABASE_URL") {
				t.Errorf("error = %v, want it to name DATABASE_URL", err)
			}
		})
	}
}

func TestLoad_RejectsBadValues(t *testing.T) {
	tests := map[string]struct {
		env  map[string]string
		want string
	}{
		"unknown mode":      {map[string]string{"APP_MODE": "staging"}, "APP_MODE"},
		"unknown log level": {map[string]string{"LOG_LEVEL": "loud"}, "LOG_LEVEL"},
		"ratio not a number": {
			map[string]string{"OTEL_TRACE_SAMPLE_RATIO": "half"}, "OTEL_TRACE_SAMPLE_RATIO",
		},
		"ratio above one": {
			map[string]string{"OTEL_TRACE_SAMPLE_RATIO": "1.5"}, "OTEL_TRACE_SAMPLE_RATIO",
		},
		"ratio below zero": {
			map[string]string{"OTEL_TRACE_SAMPLE_RATIO": "-1"}, "OTEL_TRACE_SAMPLE_RATIO",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("APP_MODE", "local")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}

			_, err := config.Load()
			if err == nil {
				t.Fatal("want an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want it to name %s", err, tc.want)
			}
		})
	}
}

// The design property worth protecting: a fresh deployment learns everything
// that is wrong in one go, instead of one variable per restart.
func TestLoad_ReportsEveryProblemAtOnce(t *testing.T) {
	clearEnv(t)
	t.Setenv("APP_MODE", "staging")
	t.Setenv("LOG_LEVEL", "loud")
	t.Setenv("OTEL_TRACE_SAMPLE_RATIO", "2")

	_, err := config.Load()
	if err == nil {
		t.Fatal("want an error")
	}

	for _, want := range []string{"APP_MODE", "LOG_LEVEL", "OTEL_TRACE_SAMPLE_RATIO"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v\nwant it to also mention %s", err, want)
		}
	}
}
