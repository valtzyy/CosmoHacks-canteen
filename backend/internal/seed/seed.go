// Package seed fills an empty database with one demo canteen so the app can
// be tried right after `docker compose up`. Every step is idempotent.
package seed

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/auth"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/catalog"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/clock"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/db"
)

// Demo accounts. They are printed in the README; never enable SEED_DEMO in production.
const (
	AdminEmail      = "admin@campus.test"
	AdminPassword   = "admin12345"
	VendorPassword  = "vendor12345"
	StudentPassword = "student12345"
)

type demoVendor struct {
	name, owner, email string
	menu               []demoItem
}

type demoItem struct {
	name, desc   string
	price, stock int32
}

var vendors = []demoVendor{
	{name: "Warung Bu Sri", owner: "Bu Sri", email: "sri@canteen.test", menu: []demoItem{
		{"Nasi Goreng Telur", "Fried rice with a fried egg and crackers", 15000, 20},
		{"Ayam Geprek", "Smashed crispy chicken with sambal and rice", 18000, 15},
		{"Mie Ayam", "Chicken noodles with bok choy", 13000, 15},
		{"Es Teh Manis", "Sweet iced tea", 4000, 40},
	}},
	{name: "Kedai Pak Budi", owner: "Pak Budi", email: "budi@canteen.test", menu: []demoItem{
		{"Soto Ayam", "Chicken soup with rice and lime", 14000, 15},
		{"Gado-gado", "Vegetables with peanut sauce", 12000, 12},
		{"Bakso", "Meatball soup", 13000, 15},
		{"Es Jeruk", "Fresh iced orange", 6000, 30},
	}},
}

var students = []struct{ name, email string }{
	{"Andi Pratama", "andi@student.test"},
	{"Sinta Lestari", "sinta@student.test"},
}

// Run creates the demo data if it does not exist yet, then makes sure every
// demo vendor has pickup slots for the next 7 days.
func Run(ctx context.Context, pool *pgxpool.Pool, loc *time.Location, log *slog.Logger) error {
	q := db.New(pool)
	if _, err := q.GetUserByEmail(ctx, AdminEmail); errors.Is(err, pgx.ErrNoRows) {
		if err := createDemoData(ctx, pool, loc); err != nil {
			return fmt.Errorf("seed demo data: %w", err)
		}
		log.Info("demo data created", "admin", AdminEmail, "vendors", len(vendors), "students", len(students))
	} else if err != nil {
		return err
	}
	return EnsureSlots(ctx, pool, loc, log)
}

func createDemoData(ctx context.Context, pool *pgxpool.Pool, loc *time.Location) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		user := func(name, email, pw string, role db.UserRole) (db.User, error) {
			h, err := auth.HashPassword(pw)
			if err != nil {
				return db.User{}, err
			}
			return q.CreateUser(ctx, db.CreateUserParams{Name: name, Email: email, PasswordHash: h, Role: role})
		}
		if _, err := user("Campus Admin", AdminEmail, AdminPassword, db.UserRoleAdmin); err != nil {
			return err
		}
		canteen, err := q.CreateCanteen(ctx, db.CreateCanteenParams{Name: "Main Canteen", Location: "Ground floor, Building A"})
		if err != nil {
			return err
		}
		today := clock.LocalDate(time.Now(), loc)
		for _, dv := range vendors {
			owner, err := user(dv.owner, dv.email, VendorPassword, db.UserRoleVendor)
			if err != nil {
				return err
			}
			v, err := q.CreateVendor(ctx, db.CreateVendorParams{CanteenID: canteen.ID, OwnerUserID: owner.ID, Name: dv.name})
			if err != nil {
				return err
			}
			for _, it := range dv.menu {
				if _, err := q.CreateMenuItem(ctx, db.CreateMenuItemParams{
					VendorID: v.ID, Name: it.name, Description: it.desc, Price: it.price,
					DailyStock: it.stock, StockDate: today, IsAvailable: true,
				}); err != nil {
					return err
				}
			}
		}
		for _, s := range students {
			if _, err := user(s.name, s.email, StudentPassword, db.UserRoleStudent); err != nil {
				return err
			}
		}
		return nil
	})
}

// EnsureSlots gives each demo vendor 15-minute slots from 07:00 to 22:00 for
// today and the next 6 days. Existing slots are kept as they are.
func EnsureSlots(ctx context.Context, pool *pgxpool.Pool, loc *time.Location, log *slog.Logger) error {
	q := db.New(pool)
	cat := catalog.NewService(pool, loc)
	created := 0
	for _, dv := range vendors {
		owner, err := q.GetUserByEmail(ctx, dv.email)
		if err != nil {
			continue // demo vendor was removed; nothing to do
		}
		v, err := q.GetVendorByOwner(ctx, owner.ID)
		if err != nil {
			continue
		}
		for d := 0; d < 7; d++ {
			day := time.Now().In(loc).AddDate(0, 0, d).Format("2006-01-02")
			slots, err := cat.CreateSlotsBulk(ctx, v.ID, catalog.BulkSlotsInput{Date: day, From: "07:00", To: "22:00", StepMinutes: 15, Capacity: 10})
			if err != nil {
				return err
			}
			created += len(slots)
		}
	}
	if created > 0 {
		log.Info("demo pickup slots created", "count", created)
	}
	return nil
}
