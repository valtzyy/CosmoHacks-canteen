package order

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/apperr"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/clock"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/db"
)

type ItemView struct {
	MenuItemID uuid.UUID `json:"menu_item_id"`
	Name       string    `json:"name"`
	Quantity   int32     `json:"quantity"`
	UnitPrice  int32     `json:"unit_price"`
}

// View is the JSON shape of an order. PickupCode is filled only for the
// student who owns the order, and only while it can still be collected.
type View struct {
	ID                  uuid.UUID      `json:"id"`
	Status              db.OrderStatus `json:"status"`
	TotalPrice          int32          `json:"total_price"`
	Note                string         `json:"note"`
	VendorID            uuid.UUID      `json:"vendor_id"`
	VendorName          string         `json:"vendor_name,omitempty"`
	CustomerName        string         `json:"customer_name,omitempty"`
	SlotID              uuid.UUID      `json:"slot_id"`
	SlotStartsAt        time.Time      `json:"slot_starts_at"`
	SlotEndsAt          time.Time      `json:"slot_ends_at"`
	PickupCode          string         `json:"pickup_code,omitempty"`
	PickupShort         string         `json:"pickup_short,omitempty"`
	PickupCodeExpiresAt time.Time      `json:"pickup_code_expires_at"`
	Items               []ItemView     `json:"items"`
	CreatedAt           time.Time      `json:"created_at"`
	UpdatedAt           time.Time      `json:"updated_at"`
}

func (v View) forVendor() View {
	v.PickupCode, v.PickupShort = "", ""
	return v
}

func codeVisible(st db.OrderStatus) bool {
	return st == db.OrderStatusPLACED || st == db.OrderStatusPREPARING || st == db.OrderStatusREADY
}

func (s *Service) view(ctx context.Context, o db.Order) (View, error) {
	slot, err := s.q.GetSlot(ctx, o.SlotID)
	if err != nil {
		return View{}, err
	}
	vendor, err := s.q.GetVendor(ctx, o.VendorID)
	if err != nil {
		return View{}, err
	}
	items, err := s.q.ListOrderItems(ctx, o.ID)
	if err != nil {
		return View{}, err
	}
	customer, err := s.q.GetUserByID(ctx, o.UserID)
	if err != nil {
		return View{}, err
	}
	v := View{
		CustomerName: customer.Name,
		ID:           o.ID, Status: o.Status, TotalPrice: o.TotalPrice, Note: o.Note,
		VendorID: o.VendorID, VendorName: vendor.Name, SlotID: o.SlotID,
		SlotStartsAt: slot.StartsAt, SlotEndsAt: slot.EndsAt,
		PickupCodeExpiresAt: o.PickupCodeExpiresAt, CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt,
		Items: make([]ItemView, 0, len(items)),
	}
	for _, it := range items {
		v.Items = append(v.Items, ItemView{MenuItemID: it.MenuItemID, Name: it.MenuItemName, Quantity: it.Quantity, UnitPrice: it.UnitPrice})
	}
	return v, nil
}

func (s *Service) viewForOwner(ctx context.Context, o db.Order) (View, error) {
	v, err := s.view(ctx, o)
	if err != nil {
		return View{}, err
	}
	if codeVisible(o.Status) {
		v.PickupCode = s.coder.Code(o.ID)
		v.PickupShort = o.PickupShort
	}
	return v, nil
}

// GetForStudent returns an order only to the student who placed it.
func (s *Service) GetForStudent(ctx context.Context, userID, orderID uuid.UUID) (View, error) {
	o, err := s.q.GetOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && o.UserID != userID) {
		return View{}, apperr.ErrNotFound
	}
	if err != nil {
		return View{}, err
	}
	return s.viewForOwner(ctx, o)
}

func (s *Service) ListForStudent(ctx context.Context, userID uuid.UUID, status db.NullOrderStatus) ([]View, error) {
	rows, err := s.q.ListUserOrders(ctx, db.ListUserOrdersParams{UserID: userID, Status: status})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	items, err := s.itemsByOrder(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(rows))
	for _, r := range rows {
		v := View{
			ID: r.ID, Status: r.Status, TotalPrice: r.TotalPrice, Note: r.Note,
			VendorID: r.VendorID, VendorName: r.VendorName, SlotID: r.SlotID,
			SlotStartsAt: r.SlotStartsAt, SlotEndsAt: r.SlotEndsAt,
			PickupCodeExpiresAt: r.PickupCodeExpiresAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			Items: items[r.ID],
		}
		if codeVisible(r.Status) {
			v.PickupCode = s.coder.Code(r.ID)
			v.PickupShort = r.PickupShort
		}
		out = append(out, v)
	}
	return out, nil
}

// ListForVendor returns the vendor's queue for one local day, optionally one slot or status.
func (s *Service) ListForVendor(ctx context.Context, vendorID uuid.UUID, slotID *uuid.UUID, status db.NullOrderStatus, date string) ([]View, error) {
	from, to, err := clock.ParseDate(date, s.now(), s.loc)
	if err != nil {
		return nil, apperr.Validation("date must be YYYY-MM-DD")
	}
	rows, err := s.q.ListVendorOrders(ctx, db.ListVendorOrdersParams{VendorID: vendorID, SlotID: slotID, Status: status, FromTs: from, ToTs: to})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	items, err := s.itemsByOrder(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(rows))
	for _, r := range rows {
		out = append(out, View{
			ID: r.ID, Status: r.Status, TotalPrice: r.TotalPrice, Note: r.Note,
			VendorID: r.VendorID, CustomerName: r.CustomerName, SlotID: r.SlotID,
			SlotStartsAt: r.SlotStartsAt, SlotEndsAt: r.SlotEndsAt,
			PickupCodeExpiresAt: r.PickupCodeExpiresAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			Items: items[r.ID],
		})
	}
	return out, nil
}

func (s *Service) itemsByOrder(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]ItemView, error) {
	out := map[uuid.UUID][]ItemView{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.q.ListOrderItemsForOrders(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.OrderID] = append(out[r.OrderID], ItemView{MenuItemID: r.MenuItemID, Name: r.MenuItemName, Quantity: r.Quantity, UnitPrice: r.UnitPrice})
	}
	return out, nil
}

// Events returns the audit trail of an order (used as the SSE backlog).
func (s *Service) Events(ctx context.Context, orderID uuid.UUID) ([]db.OrderEvent, error) {
	return s.q.ListOrderEvents(ctx, orderID)
}
