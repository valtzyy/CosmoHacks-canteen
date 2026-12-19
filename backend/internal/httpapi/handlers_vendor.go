package httpapi

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/apperr"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/catalog"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/db"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/realtime"
)

func (s *Server) vendorProfile(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"vendor": vendorFrom(r.Context())})
}

func (s *Server) updateVendorProfile(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IsOpen *bool `json:"is_open"`
	}
	if err := decode(r, &in); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	if in.IsOpen == nil {
		writeError(w, r, s.log, apperr.Validation("is_open is required"))
		return
	}
	v, err := s.q.SetVendorOpen(r.Context(), db.SetVendorOpenParams{ID: vendorFrom(r.Context()).ID, IsOpen: *in.IsOpen})
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"vendor": v})
}

func (s *Server) vendorListMenu(w http.ResponseWriter, r *http.Request) {
	items, err := s.catalog.ListMenu(r.Context(), vendorFrom(r.Context()).ID)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"menu_items": items})
}

func (s *Server) vendorCreateMenuItem(w http.ResponseWriter, r *http.Request) {
	var in catalog.MenuItemInput
	if err := decode(r, &in); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	item, err := s.catalog.CreateMenuItem(r.Context(), vendorFrom(r.Context()).ID, in)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	s.notifyMenu(item)
	writeJSON(w, http.StatusCreated, map[string]any{"menu_item": item})
}

func (s *Server) vendorUpdateMenuItem(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	var in catalog.MenuItemInput
	if err := decode(r, &in); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	item, err := s.catalog.UpdateMenuItem(r.Context(), vendorFrom(r.Context()).ID, id, in)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	s.notifyMenu(item)
	writeJSON(w, http.StatusOK, map[string]any{"menu_item": item})
}

func (s *Server) notifyMenu(item db.MenuItem) {
	s.hub.Publish(realtime.VendorTopic(item.VendorID.String()), realtime.Event{Type: "menu_updated", Data: item})
}

func (s *Server) vendorDeleteMenuItem(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err == nil {
		err = s.catalog.DeleteMenuItem(r.Context(), vendorFrom(r.Context()).ID, id)
	}
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) vendorListSlots(w http.ResponseWriter, r *http.Request) {
	slots, err := s.catalog.ListSlots(r.Context(), vendorFrom(r.Context()).ID, r.URL.Query().Get("date"))
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"slots": slots})
}

func (s *Server) vendorBulkSlots(w http.ResponseWriter, r *http.Request) {
	var in catalog.BulkSlotsInput
	if err := decode(r, &in); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	created, err := s.catalog.CreateSlotsBulk(r.Context(), vendorFrom(r.Context()).ID, in)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"created": len(created), "slots": created})
}

func (s *Server) vendorUpdateSlot(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	var in struct {
		Capacity int32 `json:"capacity"`
	}
	if err := decode(r, &in); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	sl, err := s.catalog.UpdateSlotCapacity(r.Context(), vendorFrom(r.Context()).ID, id, in.Capacity)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"slot": sl})
}

func (s *Server) vendorListOrders(w http.ResponseWriter, r *http.Request) {
	st, err := statusFilter(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	var slotID *uuid.UUID
	if v := r.URL.Query().Get("slot_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			writeError(w, r, s.log, apperr.Validation("slot_id must be a UUID"))
			return
		}
		slotID = &id
	}
	vs, err := s.orders.ListForVendor(r.Context(), vendorFrom(r.Context()).ID, slotID, st, r.URL.Query().Get("date"))
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": vs})
}

func (s *Server) vendorSetOrderStatus(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	var in struct {
		Status db.OrderStatus `json:"status"`
	}
	if err := decode(r, &in); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	if !in.Status.Valid() {
		writeError(w, r, s.log, apperr.Validation("status must be PREPARING, READY or CANCELLED"))
		return
	}
	v, err := s.orders.VendorSetStatus(r.Context(), vendorFrom(r.Context()).ID, userFrom(r.Context()).ID, id, in.Status)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"order": v})
}

func (s *Server) vendorVerifyPickup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if err := decode(r, &in); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	v, err := s.orders.VerifyPickup(r.Context(), vendorFrom(r.Context()).ID, userFrom(r.Context()).ID, in.Code)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"order": v})
}

func (s *Server) vendorEvents(w http.ResponseWriter, r *http.Request) {
	v := vendorFrom(r.Context())
	s.stream(w, r, realtime.VendorTopic(v.ID.String()), realtime.Event{Type: "hello", Data: map[string]any{"vendor_id": v.ID}})
}
