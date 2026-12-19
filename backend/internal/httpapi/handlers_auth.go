package httpapi

import (
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/apperr"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/auth"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/db"
)

type userView struct {
	ID        uuid.UUID   `json:"id"`
	Name      string      `json:"name"`
	Email     string      `json:"email"`
	Role      db.UserRole `json:"role"`
	CreatedAt time.Time   `json:"created_at"`
}

func toUserView(u db.User) userView {
	return userView{ID: u.ID, Name: u.Name, Email: u.Email, Role: u.Role, CreatedAt: u.CreatedAt}
}

type authResponse struct {
	auth.Tokens
	User userView `json:"user"`
}

type credentials struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func normalizeEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

// register creates a student account. Vendors and admins are created by an admin.
func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if err := decode(r, &in); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	in.Name, in.Email = strings.TrimSpace(in.Name), normalizeEmail(in.Email)
	if _, err := mail.ParseAddress(in.Email); err != nil || in.Name == "" || len(in.Name) > 80 {
		writeError(w, r, s.log, apperr.Validation("a name (max 80 characters) and a valid email are required"))
		return
	}
	if len(in.Password) < 8 || len(in.Password) > 72 {
		writeError(w, r, s.log, apperr.Validation("password must be 8 to 72 characters"))
		return
	}
	u, err := s.createUser(r, in, db.UserRoleStudent)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	s.respondTokens(w, r, http.StatusCreated, u)
}

func (s *Server) createUser(r *http.Request, in credentials, role db.UserRole) (db.User, error) {
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return db.User{}, err
	}
	u, err := s.q.CreateUser(r.Context(), db.CreateUserParams{Name: in.Name, Email: in.Email, PasswordHash: hash, Role: role})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return db.User{}, apperr.ErrEmailTaken
	}
	return u, err
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if err := decode(r, &in); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	u, err := s.q.GetUserByEmail(r.Context(), normalizeEmail(in.Email))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !auth.CheckPassword(u.PasswordHash, in.Password)) {
		writeError(w, r, s.log, apperr.ErrInvalidCredentials)
		return
	}
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	s.respondTokens(w, r, http.StatusOK, u)
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := decode(r, &in); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	id, _, err := s.issuer.Parse(in.RefreshToken, auth.TypeRefresh)
	if err != nil {
		writeError(w, r, s.log, apperr.New(http.StatusUnauthorized, "INVALID_REFRESH_TOKEN", "refresh token is invalid or expired"))
		return
	}
	// Re-read the user so a changed role takes effect.
	u, err := s.q.GetUserByID(r.Context(), id)
	if err != nil {
		writeError(w, r, s.log, apperr.ErrUnauthorized)
		return
	}
	s.respondTokens(w, r, http.StatusOK, u)
}

func (s *Server) respondTokens(w http.ResponseWriter, r *http.Request, status int, u db.User) {
	tok, err := s.issuer.Issue(u.ID, string(u.Role))
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, status, authResponse{Tokens: tok, User: toUserView(u)})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	u, err := s.q.GetUserByID(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		writeError(w, r, s.log, apperr.ErrUnauthorized)
		return
	}
	resp := map[string]any{"user": toUserView(u)}
	if u.Role == db.UserRoleVendor {
		if v, err := s.q.GetVendorByOwner(r.Context(), u.ID); err == nil {
			resp["vendor"] = v
		}
	}
	writeJSON(w, http.StatusOK, resp)
}
