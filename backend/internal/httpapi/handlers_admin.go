package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/apperr"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/db"
)

func (s *Server) adminCreateCanteen(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Location string `json:"location"`
	}
	if err := decode(r, &in); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		writeError(w, r, s.log, apperr.Validation("name is required"))
		return
	}
	c, err := s.q.CreateCanteen(r.Context(), db.CreateCanteenParams{Name: strings.TrimSpace(in.Name), Location: strings.TrimSpace(in.Location)})
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"canteen": c})
}

// adminCreateVendor registers a vendor and its owner account in one step.
func (s *Server) adminCreateVendor(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CanteenID     uuid.UUID `json:"canteen_id"`
		Name          string    `json:"name"`
		OwnerName     string    `json:"owner_name"`
		OwnerEmail    string    `json:"owner_email"`
		OwnerPassword string    `json:"owner_password"`
	}
	if err := decode(r, &in); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	if in.CanteenID == uuid.Nil || strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.OwnerName) == "" || len(in.OwnerPassword) < 8 {
		writeError(w, r, s.log, apperr.Validation("canteen_id, name, owner_name, owner_email and owner_password (min 8) are required"))
		return
	}
	var vendor db.Vendor
	var owner db.User
	err := pgx.BeginFunc(r.Context(), s.pool, func(tx pgx.Tx) error {
		srv := *s
		srv.q = s.q.WithTx(tx)
		var err error
		owner, err = srv.createUser(r, credentials{Name: strings.TrimSpace(in.OwnerName), Email: normalizeEmail(in.OwnerEmail), Password: in.OwnerPassword}, db.UserRoleVendor)
		if err != nil {
			return err
		}
		vendor, err = srv.q.CreateVendor(r.Context(), db.CreateVendorParams{CanteenID: in.CanteenID, OwnerUserID: owner.ID, Name: strings.TrimSpace(in.Name)})
		return err
	})
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"vendor": vendor, "owner": toUserView(owner)})
}

func (s *Server) adminStats(w http.ResponseWriter, r *http.Request) {
	parse := func(key string, def time.Time) (time.Time, error) {
		v := r.URL.Query().Get(key)
		if v == "" {
			return def, nil
		}
		return time.ParseInLocation("2006-01-02", v, s.cfg.Location)
	}
	now := s.now().In(s.cfg.Location)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, s.cfg.Location)
	from, err1 := parse("from", today.AddDate(0, 0, -6))
	to, err2 := parse("to", today)
	if err1 != nil || err2 != nil {
		writeError(w, r, s.log, apperr.Validation("from and to must be YYYY-MM-DD"))
		return
	}
	to = to.AddDate(0, 0, 1) // inclusive end date
	stats, err := s.q.AdminStats(r.Context(), db.AdminStatsParams{FromTs: from, ToTs: to})
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	busiest, err := s.q.AdminBusiestSlots(r.Context(), db.AdminBusiestSlotsParams{FromTs: from, ToTs: to})
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	cancelRate := 0.0
	if stats.TotalOrders > 0 {
		cancelRate = float64(stats.Cancelled) / float64(stats.TotalOrders)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from": from, "to": to, "stats": stats, "cancellation_rate": cancelRate, "busiest_slots": busiest,
	})
}
