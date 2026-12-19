// Package testdb starts a throwaway PostgreSQL for integration tests.
//
// By default it uses testcontainers-go to run postgres:16-alpine in Docker.
// Set TEST_DATABASE_URL to use an existing empty database instead (for
// example a CI service container). Tests are skipped when neither works.
package testdb

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/dbmigrate"
)

type DB struct {
	Pool    *pgxpool.Pool
	URL     string
	cleanup func()
}

// Start returns a migrated database, or an error explaining why none is available.
func Start(ctx context.Context) (*DB, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	cleanup := func() {}
	if url == "" {
		c, err := tcpostgres.Run(ctx, "postgres:16-alpine",
			tcpostgres.WithDatabase("canteen_test"),
			tcpostgres.WithUsername("test"),
			tcpostgres.WithPassword("test"),
			testcontainers.WithWaitStrategy(wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(60*time.Second)),
		)
		if err != nil {
			return nil, fmt.Errorf("start postgres container (is Docker running?): %w", err)
		}
		cleanup = func() { _ = c.Terminate(context.Background()) }
		url, err = c.ConnectionString(ctx, "sslmode=disable")
		if err != nil {
			cleanup()
			return nil, err
		}
	}
	if err := dbmigrate.Up(url); err != nil {
		cleanup()
		return nil, err
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		cleanup()
		return nil, err
	}
	// Enough connections that concurrency tests really run in parallel.
	cfg.MaxConns = 60
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		cleanup()
		return nil, err
	}
	return &DB{Pool: pool, URL: url, cleanup: func() { pool.Close(); cleanup() }}, nil
}

func (d *DB) Close() { d.cleanup() }

// Reset empties every table so each test starts clean.
func (d *DB) Reset(t testing.TB) {
	t.Helper()
	_, err := d.Pool.Exec(context.Background(),
		`TRUNCATE order_events, order_items, orders, pickup_slots, menu_items, vendors, canteens, users RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatalf("reset database: %v", err)
	}
}

// MiddayZone returns a fixed time zone in which the current moment is around
// noon. Order rules depend on "today" and "10 minutes before the slot", so
// tests use it to behave the same at any hour of the real day.
func MiddayZone() *time.Location {
	h := time.Now().UTC().Hour()
	offset := 12 - h
	return time.FixedZone(fmt.Sprintf("test%+d", offset), offset*3600)
}
