// Package dbmigrate applies the embedded SQL migrations with golang-migrate.
package dbmigrate

import (
	"errors"
	"fmt"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	dbfiles "github.com/valtzyy/CosmoHacks-canteen/backend/db"
)

// Up migrates the database at databaseURL (a postgres:// URL) to the latest version.
func Up(databaseURL string) error {
	src, err := iofs.New(dbfiles.Migrations, "migrations")
	if err != nil {
		return err
	}
	// golang-migrate picks its driver from the URL scheme.
	url := databaseURL
	for _, p := range []string{"postgres://", "postgresql://"} {
		if strings.HasPrefix(url, p) {
			url = "pgx5://" + strings.TrimPrefix(url, p)
		}
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, url)
	if err != nil {
		return fmt.Errorf("open migrations: %w", err)
	}
	defer m.Close()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("migrate up: %w", err)
	}
	return nil
}
