// Package httpapi is the HTTP layer: routing, auth middleware and thin
// handlers that decode requests, call a service and encode the result.
package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/time/rate"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/auth"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/catalog"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/config"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/db"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/order"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/realtime"
)

type Server struct {
	cfg     config.Config
	pool    *pgxpool.Pool
	q       *db.Queries
	orders  *order.Service
	catalog *catalog.Service
	issuer  *auth.Issuer
	hub     *realtime.Hub
	log     *slog.Logger
	limiter *userLimiter
	now     func() time.Time
}

func NewServer(cfg config.Config, pool *pgxpool.Pool, orders *order.Service, cat *catalog.Service, issuer *auth.Issuer, hub *realtime.Hub, log *slog.Logger) *Server {
	return &Server{
		cfg: cfg, pool: pool, q: db.New(pool), orders: orders, catalog: cat, issuer: issuer, hub: hub, log: log,
		// 1 order request every 2 seconds per student, bursts of 5.
		limiter: newUserLimiter(rate.Every(2*time.Second), 5),
		now:     time.Now,
	}
}

func (s *Server) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, s.requestLog, middleware.Recoverer, s.cors)

	r.Get("/healthz", s.health)
	r.Get("/docs", serveSwaggerUI)
	r.Get("/docs/openapi.yaml", serveOpenAPI)

	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/register", s.register)
		r.Post("/auth/login", s.login)
		r.Post("/auth/refresh", s.refresh)

		r.Group(func(r chi.Router) {
			r.Use(s.authenticate)
			r.Get("/me", s.me)

			// Browsing is open to every logged-in user.
			r.Get("/canteens", s.listCanteens)
			r.Get("/vendors", s.listVendors)
			r.Get("/vendors/{id}/menu", s.vendorMenu)
			r.Get("/vendors/{id}/slots", s.vendorSlots)

			r.Group(func(r chi.Router) {
				r.Use(requireRole(db.UserRoleStudent))
				r.With(s.rateLimit).Post("/orders", s.createOrder)
				r.Get("/orders", s.listMyOrders)
				r.Get("/orders/{id}", s.getMyOrder)
				r.Post("/orders/{id}/cancel", s.cancelOrder)
				r.Get("/orders/{id}/events", s.orderEvents)
			})

			r.Route("/vendor", func(r chi.Router) {
				r.Use(requireRole(db.UserRoleVendor), s.loadVendor)
				r.Get("/profile", s.vendorProfile)
				r.Patch("/profile", s.updateVendorProfile)
				r.Get("/menu-items", s.vendorListMenu)
				r.Post("/menu-items", s.vendorCreateMenuItem)
				r.Patch("/menu-items/{id}", s.vendorUpdateMenuItem)
				r.Delete("/menu-items/{id}", s.vendorDeleteMenuItem)
				r.Get("/slots", s.vendorListSlots)
				r.Post("/slots/bulk", s.vendorBulkSlots)
				r.Patch("/slots/{id}", s.vendorUpdateSlot)
				r.Get("/orders", s.vendorListOrders)
				r.Post("/orders/{id}/status", s.vendorSetOrderStatus)
				r.Post("/pickup/verify", s.vendorVerifyPickup)
				r.Get("/events", s.vendorEvents)
			})

			r.Route("/admin", func(r chi.Router) {
				r.Use(requireRole(db.UserRoleAdmin))
				r.Post("/canteens", s.adminCreateCanteen)
				r.Post("/vendors", s.adminCreateVendor)
				r.Get("/stats", s.adminStats)
			})
		})
	})
	return r
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.pool.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "db unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		if r.URL.Path == "/healthz" {
			return
		}
		s.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", ww.Status(),
			"duration_ms", time.Since(start).Milliseconds(), "request_id", middleware.GetReqID(r.Context()))
	})
}
