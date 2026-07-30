package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/metric"
)

// NewPool opens the connection pool with query tracing attached, so every
// repository call produces a span without the repository knowing about it.
func NewPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}

	cfg.ConnConfig.Tracer = otelpgx.NewTracer(otelpgx.WithTrimSQLInSpanName())
	cfg.MaxConns = 10
	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnIdleTime = 5 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	return pool, nil
}

// RegisterPoolMetrics exposes pool saturation.
//
// wait_count is the one that matters: climbing while query latency looks normal
// is pool exhaustion — requests queue before ever reaching Postgres, and no
// database metric shows it.
func RegisterPoolMetrics(m metric.Meter, pool *pgxpool.Pool) error {
	inUse, err := m.Int64ObservableGauge("db.client.connections.usage",
		metric.WithDescription("Connections currently acquired."))
	if err != nil {
		return err
	}
	maxConns, err := m.Int64ObservableGauge("db.client.connections.max")
	if err != nil {
		return err
	}
	waits, err := m.Int64ObservableCounter("db.client.connections.wait_count",
		metric.WithDescription("Acquires that had to wait for a free connection."))
	if err != nil {
		return err
	}

	_, err = m.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s := pool.Stat()
		o.ObserveInt64(inUse, int64(s.AcquiredConns()))
		o.ObserveInt64(maxConns, int64(s.MaxConns()))
		o.ObserveInt64(waits, s.EmptyAcquireCount())
		return nil
	}, inUse, maxConns, waits)
	return err
}
