// Command api runs the canteen pre-order HTTP API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // APP_TZ works even in images without zoneinfo

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/auth"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/catalog"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/config"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/dbmigrate"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/httpapi"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/jobs"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/order"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/pickup"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/realtime"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/seed"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := migrateWithRetry(ctx, cfg.DatabaseURL, log); err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if cfg.SeedDemo {
		if err := seed.Run(ctx, pool, cfg.Location, log); err != nil {
			return err
		}
	}

	hub := realtime.NewHub()
	orders := order.NewService(pool, pickup.NewCoder(cfg.PickupSecret), hub, cfg.Location, log)
	cat := catalog.NewService(pool, cfg.Location)
	issuer := auth.NewIssuer(cfg.JWTSecret, cfg.AccessTTL, cfg.RefreshTTL)

	background := []jobs.Job{{Name: "order-maintenance", Run: orders.RunMaintenance}}
	if cfg.SeedDemo {
		background = append(background, jobs.Job{Name: "demo-slots", Run: func(ctx context.Context) error {
			return seed.EnsureSlots(ctx, pool, cfg.Location, log)
		}})
	}
	go jobs.Every(ctx, cfg.JobInterval, log, background...)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           httpapi.NewServer(cfg, pool, orders, cat, issuer, hub, log).Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		// No WriteTimeout: Server-Sent Event streams stay open.
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("api listening", "addr", cfg.Addr, "tz", cfg.Location.String(), "seed_demo", cfg.SeedDemo)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
	return nil
}

// migrateWithRetry waits for the database to accept connections (it may still
// be starting under docker compose) and then applies migrations.
func migrateWithRetry(ctx context.Context, url string, log *slog.Logger) error {
	var err error
	for attempt := 1; attempt <= 30; attempt++ {
		if err = dbmigrate.Up(url); err == nil {
			return nil
		}
		log.Warn("database not ready, retrying", "attempt", attempt, "err", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return err
}
