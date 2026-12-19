// Package order holds every business rule about pre-orders: creating them
// against a limited slot and limited stock, idempotent retries, status
// changes, pickup verification and the scheduled clean-up job.
//
// HTTP handlers stay thin and call this package, so all of it can be tested
// against a real Postgres without going through HTTP.
package order

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/apperr"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/clock"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/db"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/pickup"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/realtime"
)

// OrderingCutoff is how long before a slot starts ordering closes, so the
// vendor has time to cook. It must match the interval in the ReserveSlot query.
const OrderingCutoff = 10 * time.Minute

// PickupGrace is how long after a slot ends a READY order can still be collected.
const PickupGrace = 30 * time.Minute

type Service struct {
	pool  *pgxpool.Pool
	q     *db.Queries
	coder *pickup.Coder
	hub   *realtime.Hub
	loc   *time.Location
	now   func() time.Time
	log   *slog.Logger
}

func NewService(pool *pgxpool.Pool, coder *pickup.Coder, hub *realtime.Hub, loc *time.Location, log *slog.Logger) *Service {
	return &Service{pool: pool, q: db.New(pool), coder: coder, hub: hub, loc: loc, now: time.Now, log: log}
}

// Create places an order. It returns created=false when the same
// Idempotency-Key and the same body were already used; the original order is
// returned instead of creating a second one.
func (s *Service) Create(ctx context.Context, raw CreateInput) (View, bool, error) {
	in, err := normalize(raw)
	if err != nil {
		return View{}, false, err
	}
	hash := requestHash(in)

	// Fast path for a retried request.
	if v, ok, err := s.replay(ctx, in.UserID, in.IdempotencyKey, hash); err != nil || ok {
		return v, false, err
	}

	o, err := s.createTx(ctx, in, hash)
	if isIdempotencyRace(err) {
		// Two identical requests raced; the other one won. Return its result.
		v, ok, err := s.replay(ctx, in.UserID, in.IdempotencyKey, hash)
		if err == nil && !ok {
			err = fmt.Errorf("idempotency race but no order found")
		}
		return v, false, err
	}
	if err != nil {
		return View{}, false, err
	}

	v, err := s.viewForOwner(ctx, o)
	if err != nil {
		return View{}, false, err
	}
	s.hub.Publish(realtime.VendorTopic(o.VendorID.String()), realtime.Event{Type: "order_created", Data: v.forVendor()})
	return v, true, nil
}

func (s *Service) replay(ctx context.Context, userID uuid.UUID, key string, hash []byte) (View, bool, error) {
	o, err := s.q.GetOrderByIdempotencyKey(ctx, db.GetOrderByIdempotencyKeyParams{UserID: userID, IdempotencyKey: key})
	if errors.Is(err, pgx.ErrNoRows) {
		return View{}, false, nil
	}
	if err != nil {
		return View{}, false, err
	}
	if !bytes.Equal(o.RequestHash, hash) {
		return View{}, false, apperr.ErrIdempotencyConflict
	}
	v, err := s.viewForOwner(ctx, o)
	return v, true, err
}

// createTx does everything in one transaction: reserve a seat in the slot,
// take stock for each item, write the order. Any failure rolls all of it back,
// so a sold-out item can never leave a slot seat taken.
func (s *Service) createTx(ctx context.Context, in CreateInput, hash []byte) (db.Order, error) {
	var created db.Order
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		now := s.now()

		slot, err := q.GetSlot(ctx, in.SlotID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.New(404, "SLOT_NOT_FOUND", "pickup slot not found")
		}
		if err != nil {
			return err
		}
		vendor, err := q.GetVendor(ctx, slot.VendorID)
		if err != nil {
			return err
		}
		if !vendor.IsOpen {
			return apperr.ErrVendorClosed
		}

		dayStart, dayEnd := clock.DayBounds(now, s.loc)
		if _, err := q.ReserveSlot(ctx, db.ReserveSlotParams{ID: slot.ID, DayStart: dayStart, DayEnd: dayEnd}); err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if !slot.StartsAt.After(now.Add(OrderingCutoff)) || slot.StartsAt.Before(dayStart) || !slot.StartsAt.Before(dayEnd) {
				return apperr.ErrSlotClosed
			}
			return apperr.ErrSlotFull
		}

		var total int32
		prices := make([]int32, len(in.Items))
		for i, it := range in.Items {
			row, err := q.DecrementStock(ctx, db.DecrementStockParams{Qty: int32(it.Quantity), ID: it.MenuItemID, VendorID: vendor.ID})
			if err != nil {
				if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
				return s.whyNoStock(ctx, q, it.MenuItemID, vendor.ID)
			}
			prices[i] = row.Price
			total += row.Price * int32(it.Quantity)
		}

		id := uuid.New()
		code := s.coder.Code(id)
		created, err = q.CreateOrder(ctx, db.CreateOrderParams{
			ID:                  id,
			UserID:              in.UserID,
			VendorID:            vendor.ID,
			SlotID:              slot.ID,
			TotalPrice:          total,
			Note:                in.Note,
			IdempotencyKey:      in.IdempotencyKey,
			RequestHash:         hash,
			PickupCodeHash:      pickup.Hash(code),
			PickupShort:         pickup.Short(code),
			PickupCodeExpiresAt: slot.EndsAt.Add(PickupGrace),
		})
		if err != nil {
			return err
		}
		for i, it := range in.Items {
			if _, err := q.CreateOrderItem(ctx, db.CreateOrderItemParams{
				OrderID: id, MenuItemID: it.MenuItemID, Quantity: int32(it.Quantity), UnitPrice: prices[i],
			}); err != nil {
				return err
			}
		}
		_, err = q.InsertOrderEvent(ctx, db.InsertOrderEventParams{
			OrderID: id, ToStatus: db.OrderStatusPLACED, ActorUserID: &in.UserID,
		})
		return err
	})
	return created, err
}

func (s *Service) whyNoStock(ctx context.Context, q *db.Queries, itemID, vendorID uuid.UUID) error {
	item, err := q.GetMenuItem(ctx, itemID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && item.VendorID != vendorID) {
		return apperr.Validation("menu item " + itemID.String() + " does not belong to this vendor")
	}
	if err != nil {
		return err
	}
	if !item.IsAvailable {
		return &apperr.Error{Status: apperr.ErrItemUnavailable.Status, Code: apperr.ErrItemUnavailable.Code,
			Message: "pre-order for " + item.Name + " is closed"}
	}
	return &apperr.Error{Status: apperr.ErrOutOfStock.Status, Code: apperr.ErrOutOfStock.Code,
		Message: fmt.Sprintf("only %d %s left for pre-order today", item.StockLeft, item.Name)}
}

func isIdempotencyRace(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "orders_user_id_idempotency_key_key"
}

// Cancel lets a student cancel their own order while it is still PLACED.
func (s *Service) Cancel(ctx context.Context, userID, orderID uuid.UUID) (View, error) {
	return s.transition(ctx, orderID, db.OrderStatusCANCELLED, ActorStudent, &userID, func(o db.Order) error {
		if o.UserID != userID {
			return apperr.ErrNotFound
		}
		return nil
	})
}

// VendorSetStatus moves an order of this vendor to PREPARING, READY or CANCELLED.
func (s *Service) VendorSetStatus(ctx context.Context, vendorID, actorID, orderID uuid.UUID, to db.OrderStatus) (View, error) {
	if to == db.OrderStatusPICKEDUP {
		return View{}, apperr.Validation("use the pickup verification endpoint to mark an order as picked up")
	}
	return s.transition(ctx, orderID, to, ActorVendor, &actorID, func(o db.Order) error {
		if o.VendorID != vendorID {
			return apperr.ErrNotFound
		}
		return nil
	})
}

func (s *Service) transition(ctx context.Context, orderID uuid.UUID, to db.OrderStatus, actor Actor, actorID *uuid.UUID, authorize func(db.Order) error) (View, error) {
	var updated db.Order
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		o, err := q.GetOrderForUpdate(ctx, orderID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := authorize(o); err != nil {
			return err
		}
		if !CanTransition(actor, o.Status, to) {
			return &apperr.Error{Status: apperr.ErrInvalidTransition.Status, Code: apperr.ErrInvalidTransition.Code,
				Message: fmt.Sprintf("cannot move order from %s to %s", o.Status, to)}
		}
		updated, err = s.applyTransition(ctx, q, o, to, actorID)
		return err
	})
	if err != nil {
		return View{}, err
	}
	return s.afterTransition(ctx, updated)
}

// applyTransition must run inside a transaction.
func (s *Service) applyTransition(ctx context.Context, q *db.Queries, o db.Order, to db.OrderStatus, actorID *uuid.UUID) (db.Order, error) {
	updated, err := q.TransitionOrder(ctx, db.TransitionOrderParams{ID: o.ID, FromStatus: o.Status, ToStatus: to})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Order{}, apperr.ErrInvalidTransition
	}
	if err != nil {
		return db.Order{}, err
	}
	if releasesCapacity(to) {
		if err := s.release(ctx, q, o); err != nil {
			return db.Order{}, err
		}
	}
	from := db.NullOrderStatus{OrderStatus: o.Status, Valid: true}
	_, err = q.InsertOrderEvent(ctx, db.InsertOrderEventParams{OrderID: o.ID, FromStatus: from, ToStatus: to, ActorUserID: actorID})
	return updated, err
}

// release gives back the slot seat and today's pre-order stock.
func (s *Service) release(ctx context.Context, q *db.Queries, o db.Order) error {
	if err := q.ReleaseSlot(ctx, o.SlotID); err != nil {
		return err
	}
	items, err := q.ListOrderItems(ctx, o.ID)
	if err != nil {
		return err
	}
	today := clock.LocalDate(s.now(), s.loc)
	for _, it := range items {
		if err := q.RestoreStock(ctx, db.RestoreStockParams{Qty: it.Quantity, ID: it.MenuItemID, Today: today}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) afterTransition(ctx context.Context, o db.Order) (View, error) {
	v, err := s.view(ctx, o)
	if err != nil {
		return View{}, err
	}
	s.publish(v)
	return v, nil
}

func (s *Service) publish(v View) {
	ev := realtime.Event{Type: "order_status", Data: map[string]any{"id": v.ID, "status": v.Status, "updated_at": v.UpdatedAt}}
	s.hub.Publish(realtime.OrderTopic(v.ID.String()), ev)
	s.hub.Publish(realtime.VendorTopic(v.VendorID.String()), realtime.Event{Type: "order_updated", Data: v.forVendor()})
}

// VerifyPickup checks a scanned QR code (or the 6-character short code typed
// by hand) and marks the order PICKED_UP. A code can be used only once.
func (s *Service) VerifyPickup(ctx context.Context, vendorID, actorID uuid.UUID, code string) (View, error) {
	code = pickup.Normalize(code)
	if code == "" {
		return View{}, apperr.Validation("code is required")
	}
	hash := pickup.Hash(code)
	if len(code) == pickup.ShortLen {
		matches, err := s.q.FindReadyByShortCode(ctx, db.FindReadyByShortCodeParams{VendorID: vendorID, PickupShort: code})
		if err != nil {
			return View{}, err
		}
		switch len(matches) {
		case 0:
			return View{}, apperr.ErrInvalidPickupCode
		case 1:
			hash = matches[0].PickupCodeHash
		default:
			return View{}, apperr.ErrAmbiguousShortCode
		}
	}

	var picked db.Order
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		o, err := q.PickUpByCodeHash(ctx, db.PickUpByCodeHashParams{CodeHash: hash, VendorID: vendorID})
		if errors.Is(err, pgx.ErrNoRows) {
			return s.whyPickupFailed(ctx, q, hash, vendorID)
		}
		if err != nil {
			return err
		}
		picked = o
		_, err = q.InsertOrderEvent(ctx, db.InsertOrderEventParams{
			OrderID:     o.ID,
			FromStatus:  db.NullOrderStatus{OrderStatus: db.OrderStatusREADY, Valid: true},
			ToStatus:    db.OrderStatusPICKEDUP,
			ActorUserID: &actorID,
		})
		return err
	})
	if err != nil {
		return View{}, err
	}
	return s.afterTransition(ctx, picked)
}

func (s *Service) whyPickupFailed(ctx context.Context, q *db.Queries, hash []byte, vendorID uuid.UUID) error {
	o, err := q.GetOrderByCodeHash(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && o.VendorID != vendorID) {
		return apperr.ErrInvalidPickupCode
	}
	if err != nil {
		return err
	}
	switch o.Status {
	case db.OrderStatusPICKEDUP:
		return apperr.New(409, "ALREADY_PICKED_UP", "this order was already picked up")
	case db.OrderStatusREADY:
		return apperr.New(410, "PICKUP_CODE_EXPIRED", "the pickup window for this order has passed")
	default:
		return apperr.New(409, "ORDER_NOT_READY", fmt.Sprintf("order is %s, not READY yet", o.Status))
	}
}

// RunMaintenance is the scheduled job. Every statement is a conditional
// UPDATE ... RETURNING, so running it twice (or on two replicas) is harmless.
func (s *Service) RunMaintenance(ctx context.Context) error {
	now := s.now()
	if n, err := s.q.ResetDailyStock(ctx, clock.LocalDate(now, s.loc)); err != nil {
		return fmt.Errorf("reset daily stock: %w", err)
	} else if n > 0 {
		s.log.Info("daily pre-order stock reset", "items", n)
	}

	var changed []db.Order
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		expired, err := q.ExpireReadyOrders(ctx)
		if err != nil {
			return err
		}
		for _, r := range expired {
			if _, err := q.InsertOrderEvent(ctx, db.InsertOrderEventParams{
				OrderID: r.ID, FromStatus: db.NullOrderStatus{OrderStatus: db.OrderStatusREADY, Valid: true}, ToStatus: db.OrderStatusEXPIRED,
			}); err != nil {
				return err
			}
			o, err := q.GetOrder(ctx, r.ID)
			if err != nil {
				return err
			}
			changed = append(changed, o)
		}

		stale, err := q.CancelStalePlacedOrders(ctx)
		if err != nil {
			return err
		}
		for _, r := range stale {
			o, err := q.GetOrder(ctx, r.ID)
			if err != nil {
				return err
			}
			if err := s.release(ctx, q, o); err != nil {
				return err
			}
			if _, err := q.InsertOrderEvent(ctx, db.InsertOrderEventParams{
				OrderID: r.ID, FromStatus: db.NullOrderStatus{OrderStatus: db.OrderStatusPLACED, Valid: true}, ToStatus: db.OrderStatusCANCELLED,
			}); err != nil {
				return err
			}
			changed = append(changed, o)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, o := range changed {
		if v, err := s.view(ctx, o); err == nil {
			s.publish(v)
		}
	}
	if len(changed) > 0 {
		s.log.Info("maintenance changed orders", "count", len(changed))
	}
	return nil
}
