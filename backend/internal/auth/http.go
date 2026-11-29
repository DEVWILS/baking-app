package auth

import (
	"context"
	"net/http"

	"github.com/devwils/baking-app/backend/internal/db"
	"github.com/devwils/baking-app/backend/internal/httpx"
)

const CookieName = "ch_session"

type ctxKey struct{}

// UserFrom returns the signed-in user that RequireUser stored.
func UserFrom(ctx context.Context) (db.User, error) {
	u, ok := ctx.Value(ctxKey{}).(db.User)
	if !ok {
		return db.User{}, errNoUser
	}
	return u, nil
}

// WithUser stores u in ctx. Tests use it to call handlers directly.
func WithUser(ctx context.Context, u db.User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

// Handlers serves the /auth endpoints.
type Handlers struct {
	svc          *Service
	cookieSecure bool
}

func NewHandlers(svc *Service, cookieSecure bool) *Handlers {
	return &Handlers{svc: svc, cookieSecure: cookieSecure}
}

func (h *Handlers) Register(w http.ResponseWriter, r *http.Request) {
	var in RegisterInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	user, token, err := h.svc.Register(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.setCookie(w, token)
	httpx.Logger(r.Context()).Info("user registered", "user_id", user.ID)
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"user": ToDTO(user)})
}

func (h *Handlers) Login(w http.ResponseWriter, r *http.Request) {
	var in LoginInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	user, token, err := h.svc.Login(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.setCookie(w, token)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"user": ToDTO(user)})
}

func (h *Handlers) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil {
		if err := h.svc.Logout(r.Context(), c.Value); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: h.cookieSecure, SameSite: http.SameSiteLaxMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) Me(w http.ResponseWriter, r *http.Request) {
	user, err := UserFrom(r.Context())
	if err != nil {
		httpx.WriteError(w, r, httpx.ErrUnauthenticated)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"user": ToDTO(user)})
}

func (h *Handlers) setCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(SessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// RequireUser loads the session's user or answers 401.
func (s *Service) RequireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil {
			httpx.WriteError(w, r, httpx.ErrUnauthenticated)
			return
		}
		user, err := s.UserForToken(r.Context(), c.Value)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		ctx := WithUser(r.Context(), user)
		ctx = httpx.WithLogger(ctx, httpx.Logger(ctx).With("user_id", user.ID))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireAdmin loads the session's user and answers 403 unless they are
// an admin.
func (s *Service) RequireAdmin(next http.Handler) http.Handler {
	return s.RequireUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _ := UserFrom(r.Context())
		if user.Role != RoleAdmin {
			httpx.WriteError(w, r, httpx.ErrForbidden)
			return
		}
		next.ServeHTTP(w, r)
	}))
}
