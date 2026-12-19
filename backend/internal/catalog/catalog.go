// Package catalog manages what vendors offer: menu items with their daily
// pre-order allocation, and pickup slots.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/apperr"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/clock"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/db"
)

type Service struct {
	pool *pgxpool.Pool
	q    *db.Queries
	loc  *time.Location
	now  func() time.Time
}

func NewService(pool *pgxpool.Pool, loc *time.Location) *Service {
	return &Service{pool: pool, q: db.New(pool), loc: loc, now: time.Now}
}

// ---- menu ----

type MenuItemInput struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Price       *int32  `json:"price"`
	DailyStock  *int32  `json:"daily_stock"`
	IsAvailable *bool   `json:"is_available"`
}

func (in MenuItemInput) validate(creating bool) error {
	if creating && (in.Name == nil || in.Price == nil) {
		return apperr.Validation("name and price are required")
	}
	if in.Name != nil && (strings.TrimSpace(*in.Name) == "" || len(*in.Name) > 80) {
		return apperr.Validation("name must be 1 to 80 characters")
	}
	if in.Description != nil && len(*in.Description) > 300 {
		return apperr.Validation("description is at most 300 characters")
	}
	if in.Price != nil && (*in.Price <= 0 || *in.Price > 1_000_000) {
		return apperr.Validation("price must be between 1 and 1,000,000 rupiah")
	}
	if in.DailyStock != nil && (*in.DailyStock < 0 || *in.DailyStock > 10_000) {
		return apperr.Validation("daily_stock must be between 0 and 10,000")
	}
	return nil
}

func (s *Service) ListMenu(ctx context.Context, vendorID uuid.UUID) ([]db.MenuItem, error) {
	return s.q.ListMenuItems(ctx, vendorID)
}

func (s *Service) CreateMenuItem(ctx context.Context, vendorID uuid.UUID, in MenuItemInput) (db.MenuItem, error) {
	if err := in.validate(true); err != nil {
		return db.MenuItem{}, err
	}
	p := db.CreateMenuItemParams{
		VendorID: vendorID, Name: strings.TrimSpace(*in.Name), Price: *in.Price,
		StockDate: clock.LocalDate(s.now(), s.loc), IsAvailable: true,
	}
	if in.Description != nil {
		p.Description = strings.TrimSpace(*in.Description)
	}
	if in.DailyStock != nil {
		p.DailyStock = *in.DailyStock
	}
	if in.IsAvailable != nil {
		p.IsAvailable = *in.IsAvailable
	}
	return s.q.CreateMenuItem(ctx, p)
}

func (s *Service) UpdateMenuItem(ctx context.Context, vendorID, id uuid.UUID, in MenuItemInput) (db.MenuItem, error) {
	if err := in.validate(false); err != nil {
		return db.MenuItem{}, err
	}
	p := db.UpdateMenuItemParams{ID: id, VendorID: vendorID}
	if in.Name != nil {
		p.Name = pgtype.Text{String: strings.TrimSpace(*in.Name), Valid: true}
	}
	if in.Description != nil {
		p.Description = pgtype.Text{String: strings.TrimSpace(*in.Description), Valid: true}
	}
	if in.Price != nil {
		p.Price = pgtype.Int4{Int32: *in.Price, Valid: true}
	}
	if in.DailyStock != nil {
		p.DailyStock = pgtype.Int4{Int32: *in.DailyStock, Valid: true}
	}
	if in.IsAvailable != nil {
		p.IsAvailable = pgtype.Bool{Bool: *in.IsAvailable, Valid: true}
	}
	item, err := s.q.UpdateMenuItem(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.MenuItem{}, apperr.ErrNotFound
	}
	return item, err
}

func (s *Service) DeleteMenuItem(ctx context.Context, vendorID, id uuid.UUID) error {
	n, err := s.q.DeleteMenuItem(ctx, db.DeleteMenuItemParams{ID: id, VendorID: vendorID})
	if err != nil {
		return err
	}
	if n == 0 {
		item, err := s.q.GetMenuItem(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && item.VendorID != vendorID) {
			return apperr.ErrNotFound
		}
		if err != nil {
			return err
		}
		return apperr.ErrMenuItemInUse
	}
	return nil
}

// ---- slots ----

type SlotView struct {
	db.PickupSlot
	Remaining int32 `json:"remaining"`
	// Orderable is false once ordering has closed for this slot.
	Orderable bool `json:"orderable"`
}

func (s *Service) toView(sl db.PickupSlot) SlotView {
	now := s.now()
	dayStart, dayEnd := clock.DayBounds(now, s.loc)
	open := sl.StartsAt.After(now.Add(10*time.Minute)) && !sl.StartsAt.Before(dayStart) && sl.StartsAt.Before(dayEnd)
	return SlotView{PickupSlot: sl, Remaining: sl.Capacity - sl.BookedCount, Orderable: open && sl.BookedCount < sl.Capacity}
}

func (s *Service) ListSlots(ctx context.Context, vendorID uuid.UUID, date string) ([]SlotView, error) {
	from, to, err := clock.ParseDate(date, s.now(), s.loc)
	if err != nil {
		return nil, apperr.Validation("date must be YYYY-MM-DD")
	}
	rows, err := s.q.ListSlots(ctx, db.ListSlotsParams{VendorID: vendorID, FromTs: from, ToTs: to})
	if err != nil {
		return nil, err
	}
	out := make([]SlotView, len(rows))
	for i, r := range rows {
		out[i] = s.toView(r)
	}
	return out, nil
}

type BulkSlotsInput struct {
	Date        string `json:"date"`  // YYYY-MM-DD, local
	From        string `json:"from"`  // HH:MM
	To          string `json:"to"`    // HH:MM, exclusive end of the last slot
	StepMinutes int    `json:"step_minutes"`
	Capacity    int32  `json:"capacity"`
}

type SlotTime struct{ Start, End time.Time }

// GenerateSlotTimes splits [from, to) on a local date into equal slots.
func GenerateSlotTimes(in BulkSlotsInput, loc *time.Location) ([]SlotTime, error) {
	if in.StepMinutes == 0 {
		in.StepMinutes = 15
	}
	if in.StepMinutes < 5 || in.StepMinutes > 120 {
		return nil, apperr.Validation("step_minutes must be between 5 and 120")
	}
	day, err := time.ParseInLocation("2006-01-02", in.Date, loc)
	if err != nil {
		return nil, apperr.Validation("date must be YYYY-MM-DD")
	}
	parse := func(hhmm string) (time.Time, error) {
		t, err := time.Parse("15:04", hhmm)
		if err != nil {
			return time.Time{}, apperr.Validation("from and to must be HH:MM")
		}
		return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, loc), nil
	}
	start, err := parse(in.From)
	if err != nil {
		return nil, err
	}
	end, err := parse(in.To)
	if err != nil {
		return nil, err
	}
	if !end.After(start) {
		return nil, apperr.Validation("to must be after from")
	}
	step := time.Duration(in.StepMinutes) * time.Minute
	var out []SlotTime
	for t := start; !t.Add(step).After(end); t = t.Add(step) {
		out = append(out, SlotTime{Start: t, End: t.Add(step)})
	}
	if len(out) == 0 {
		return nil, apperr.Validation("the time range is shorter than one slot")
	}
	if len(out) > 96 {
		return nil, apperr.Validation("at most 96 slots per request")
	}
	return out, nil
}

// CreateSlotsBulk creates a day of slots. Slots that already exist (same
// start time) are left untouched, so the call can safely be repeated.
func (s *Service) CreateSlotsBulk(ctx context.Context, vendorID uuid.UUID, in BulkSlotsInput) ([]SlotView, error) {
	if in.Capacity < 1 || in.Capacity > 500 {
		return nil, apperr.Validation("capacity must be between 1 and 500")
	}
	times, err := GenerateSlotTimes(in, s.loc)
	if err != nil {
		return nil, err
	}
	var created []SlotView
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		for _, t := range times {
			sl, err := q.CreateSlot(ctx, db.CreateSlotParams{VendorID: vendorID, StartsAt: t.Start, EndsAt: t.End, Capacity: in.Capacity})
			if errors.Is(err, pgx.ErrNoRows) {
				continue // already existed
			}
			if err != nil {
				return err
			}
			created = append(created, s.toView(sl))
		}
		return nil
	})
	if created == nil {
		created = []SlotView{}
	}
	return created, err
}

func (s *Service) UpdateSlotCapacity(ctx context.Context, vendorID, id uuid.UUID, capacity int32) (SlotView, error) {
	if capacity < 1 || capacity > 500 {
		return SlotView{}, apperr.Validation("capacity must be between 1 and 500")
	}
	sl, err := s.q.UpdateSlotCapacity(ctx, db.UpdateSlotCapacityParams{ID: id, VendorID: vendorID, Capacity: capacity})
	if errors.Is(err, pgx.ErrNoRows) {
		cur, err := s.q.GetSlot(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && cur.VendorID != vendorID) {
			return SlotView{}, apperr.ErrNotFound
		}
		if err != nil {
			return SlotView{}, err
		}
		return SlotView{}, &apperr.Error{Status: apperr.ErrCapacityBelowBooked.Status, Code: apperr.ErrCapacityBelowBooked.Code,
			Message: fmt.Sprintf("%d orders are already booked in this slot", cur.BookedCount)}
	}
	if err != nil {
		return SlotView{}, err
	}
	return s.toView(sl), nil
}
