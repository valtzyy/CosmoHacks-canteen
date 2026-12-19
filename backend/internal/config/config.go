// Package config reads all runtime configuration from environment variables.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Addr         string
	DatabaseURL  string
	JWTSecret    []byte
	PickupSecret []byte
	AccessTTL    time.Duration
	RefreshTTL   time.Duration
	Location     *time.Location
	SeedDemo     bool
	CORSOrigin   string
	JobInterval  time.Duration
}

func Load() (Config, error) {
	tzName := env("APP_TZ", "Asia/Jakarta")
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		return Config{}, fmt.Errorf("APP_TZ %q: %w", tzName, err)
	}
	c := Config{
		Addr:         env("ADDR", ":8080"),
		DatabaseURL:  env("DATABASE_URL", "postgres://canteen:canteen@localhost:5432/canteen?sslmode=disable"),
		JWTSecret:    []byte(env("JWT_SECRET", "dev-jwt-secret-change-me")),
		PickupSecret: []byte(env("PICKUP_SECRET", "dev-pickup-secret-change-me")),
		AccessTTL:    durationEnv("ACCESS_TTL", 2*time.Hour),
		RefreshTTL:   durationEnv("REFRESH_TTL", 7*24*time.Hour),
		Location:     loc,
		SeedDemo:     boolEnv("SEED_DEMO", false),
		CORSOrigin:   env("CORS_ORIGIN", "*"),
		JobInterval:  durationEnv("JOB_INTERVAL", 5*time.Minute),
	}
	if len(c.JWTSecret) < 16 || len(c.PickupSecret) < 16 {
		return Config{}, fmt.Errorf("JWT_SECRET and PICKUP_SECRET must be at least 16 characters")
	}
	return c, nil
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func boolEnv(key string, def bool) bool {
	v, err := strconv.ParseBool(env(key, strconv.FormatBool(def)))
	if err != nil {
		return def
	}
	return v
}

func durationEnv(key string, def time.Duration) time.Duration {
	v, err := time.ParseDuration(env(key, def.String()))
	if err != nil {
		return def
	}
	return v
}
