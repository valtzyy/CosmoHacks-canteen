package httpapi

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/time/rate"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/apperr"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/auth"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/db"
)

type ctxKey int

const (
	ctxUser ctxKey = iota
	ctxVendor
)

type principal struct {
	ID   uuid.UUID
	Role db.UserRole
}

func userFrom(ctx context.Context) principal   { return ctx.Value(ctxUser).(principal) }
func vendorFrom(ctx context.Context) db.Vendor { return ctx.Value(ctxVendor).(db.Vendor) }

// authenticate accepts "Authorization: Bearer <token>". Browsers cannot set
// headers on an EventSource, so SSE endpoints may pass ?access_token= instead.
func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || token == r.Header.Get("Authorization") {
			token = ""
			if strings.HasSuffix(r.URL.Path, "/events") {
				token = r.URL.Query().Get("access_token")
			}
		}
		if token == "" {
			writeError(w, r, s.log, apperr.ErrUnauthorized)
			return
		}
		id, role, err := s.issuer.Parse(token, auth.TypeAccess)
		if err != nil {
			writeError(w, r, s.log, apperr.ErrUnauthorized)
			return
		}
		ctx := context.WithValue(r.Context(), ctxUser, principal{ID: id, Role: db.UserRole(role)})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func requireRole(roles ...db.UserRole) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := userFrom(r.Context())
			for _, role := range roles {
				if p.Role == role {
					next.ServeHTTP(w, r)
					return
				}
			}
			writeJSON(w, http.StatusForbidden, errorBody{Error: struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			}{"FORBIDDEN", "this endpoint is for " + string(roles[0]) + " accounts"}})
		})
	}
}

// loadVendor attaches the vendor owned by the logged-in vendor account.
func (s *Server) loadVendor(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, err := s.q.GetVendorByOwner(r.Context(), userFrom(r.Context()).ID)
		if err != nil {
			writeError(w, r, s.log, apperr.New(http.StatusForbidden, "NO_VENDOR", "this account has no vendor yet"))
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxVendor, v)))
	})
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", s.cfg.CORSOrigin)
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// userLimiter is a per-user token bucket, used on order creation.
type userLimiter struct {
	mu      sync.Mutex
	every   rate.Limit
	burst   int
	buckets map[uuid.UUID]*bucket
}

type bucket struct {
	lim  *rate.Limiter
	seen time.Time
}

func newUserLimiter(every rate.Limit, burst int) *userLimiter {
	return &userLimiter{every: every, burst: burst, buckets: map[uuid.UUID]*bucket{}}
}

func (l *userLimiter) allow(id uuid.UUID) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.buckets) > 10_000 { // drop idle buckets so memory stays bounded
		for k, b := range l.buckets {
			if now.Sub(b.seen) > 10*time.Minute {
				delete(l.buckets, k)
			}
		}
	}
	b, ok := l.buckets[id]
	if !ok {
		b = &bucket{lim: rate.NewLimiter(l.every, l.burst)}
		l.buckets[id] = b
	}
	b.seen = now
	return b.lim.Allow()
}

func (s *Server) rateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.limiter.allow(userFrom(r.Context()).ID) {
			w.Header().Set("Retry-After", "5")
			writeError(w, r, s.log, apperr.ErrRateLimited)
			return
		}
		next.ServeHTTP(w, r)
	})
}
