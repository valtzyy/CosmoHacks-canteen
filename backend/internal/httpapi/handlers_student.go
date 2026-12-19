package httpapi

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/apperr"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/db"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/order"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/realtime"
)

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		return uuid.Nil, apperr.ErrNotFound
	}
	return id, nil
}

func statusFilter(r *http.Request) (db.NullOrderStatus, error) {
	v := r.URL.Query().Get("status")
	if v == "" {
		return db.NullOrderStatus{}, nil
	}
	st := db.OrderStatus(v)
	if !st.Valid() {
		return db.NullOrderStatus{}, apperr.Validation("unknown status " + v)
	}
	return db.NullOrderStatus{OrderStatus: st, Valid: true}, nil
}

func (s *Server) listCanteens(w http.ResponseWriter, r *http.Request) {
	cs, err := s.q.ListCanteens(r.Context())
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"canteens": cs})
}

func (s *Server) listVendors(w http.ResponseWriter, r *http.Request) {
	var canteenID *uuid.UUID
	if v := r.URL.Query().Get("canteen_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			writeError(w, r, s.log, apperr.Validation("canteen_id must be a UUID"))
			return
		}
		canteenID = &id
	}
	vs, err := s.q.ListVendors(r.Context(), canteenID)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"vendors": vs})
}

func (s *Server) vendorByPath(r *http.Request) (db.Vendor, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return db.Vendor{}, err
	}
	v, err := s.q.GetVendor(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Vendor{}, apperr.ErrNotFound
	}
	return v, err
}

func (s *Server) vendorMenu(w http.ResponseWriter, r *http.Request) {
	v, err := s.vendorByPath(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	items, err := s.catalog.ListMenu(r.Context(), v.ID)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"vendor": v, "menu_items": items})
}

func (s *Server) vendorSlots(w http.ResponseWriter, r *http.Request) {
	v, err := s.vendorByPath(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	slots, err := s.catalog.ListSlots(r.Context(), v.ID, r.URL.Query().Get("date"))
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"slots": slots})
}

// createOrder answers 201 for a new order and 200 when an Idempotency-Key
// retry returns the order that already exists.
func (s *Server) createOrder(w http.ResponseWriter, r *http.Request) {
	var in order.CreateInput
	if err := decode(r, &in); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	in.UserID = userFrom(r.Context()).ID
	in.IdempotencyKey = r.Header.Get("Idempotency-Key")
	v, created, err := s.orders.Create(r.Context(), in)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"order": v, "created": created})
}

func (s *Server) listMyOrders(w http.ResponseWriter, r *http.Request) {
	st, err := statusFilter(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	vs, err := s.orders.ListForStudent(r.Context(), userFrom(r.Context()).ID, st)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": vs})
}

func (s *Server) getMyOrder(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err == nil {
		var v order.View
		if v, err = s.orders.GetForStudent(r.Context(), userFrom(r.Context()).ID, id); err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"order": v})
			return
		}
	}
	writeError(w, r, s.log, err)
}

func (s *Server) cancelOrder(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err == nil {
		var v order.View
		if v, err = s.orders.Cancel(r.Context(), userFrom(r.Context()).ID, id); err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"order": v})
			return
		}
	}
	writeError(w, r, s.log, err)
}

func (s *Server) orderEvents(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	v, err := s.orders.GetForStudent(r.Context(), userFrom(r.Context()).ID, id)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	s.stream(w, r, realtime.OrderTopic(id.String()), realtime.Event{Type: "snapshot", Data: v})
}
