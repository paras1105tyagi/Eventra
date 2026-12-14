package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/paras1105tyagi/eventra/backend/internal/httpjson"
)

const SessionCookieName = "eventra_session"

type authService interface {
	Register(ctx context.Context, in RegisterInput) (User, Organization, error)
	Login(ctx context.Context, email, password string) (User, Session, error)
	Authenticate(ctx context.Context, token string) (User, error)
	Logout(ctx context.Context, token string) error
	ListOrganizations(ctx context.Context, userID uuid.UUID) ([]Membership, error)
	GetMembership(ctx context.Context, orgID, userID uuid.UUID) (Membership, error)
}

type Handler struct {
	service       authService
	logger        *slog.Logger
	secureCookies bool
}

func NewHandler(service authService, logger *slog.Logger, secureCookies bool) *Handler {
	return &Handler{service: service, logger: logger, secureCookies: secureCookies}
}

func (h *Handler) Routes() http.Handler {
	router := chi.NewRouter()
	router.Post("/register", h.register)
	router.Post("/login", h.login)
	router.Post("/logout", h.logout)

	router.Group(func(r chi.Router) {
		r.Use(h.RequireSession)
		r.Get("/me", h.me)
	})

	return router
}

type contextKey struct{}

func UserFromContext(ctx context.Context) (User, bool) {
	user, ok := ctx.Value(contextKey{}).(User)
	return user, ok
}

func (h *Handler) RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(SessionCookieName)
		if err != nil {
			httpjson.Error(w, http.StatusUnauthorized, "unauthenticated", "you must be logged in")
			return
		}

		user, err := h.service.Authenticate(r.Context(), cookie.Value)
		if errors.Is(err, ErrUnauthenticated) {
			h.clearSessionCookie(w)
			httpjson.Error(w, http.StatusUnauthorized, "unauthenticated", "you must be logged in")
			return
		}
		if err != nil {
			h.logger.Error("authenticate session failed", "error", err)
			httpjson.Error(w, http.StatusInternalServerError, "internal_error", "something went wrong")
			return
		}

		ctx := context.WithValue(r.Context(), contextKey{}, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type registerRequest struct {
	Email            string `json:"email"`
	Password         string `json:"password"`
	OrganizationName string `json:"organization_name"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userResponse struct {
	ID        uuid.UUID `json:"id"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

type organizationResponse struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

type registerResponse struct {
	User         userResponse         `json:"user"`
	Organization organizationResponse `json:"organization"`
}

type meResponse struct {
	User          userResponse           `json:"user"`
	Organizations []organizationResponse `json:"organizations"`
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if !h.decode(w, r, &req) {
		return
	}

	user, org, err := h.service.Register(r.Context(), RegisterInput{
		Email:            req.Email,
		Password:         req.Password,
		OrganizationName: req.OrganizationName,
	})
	if err != nil {
		var validationErr *ValidationError
		switch {
		case errors.As(err, &validationErr):
			httpjson.Error(w, http.StatusBadRequest, "validation_failed", validationErr.Error())
		case errors.Is(err, ErrEmailTaken):
			httpjson.Error(w, http.StatusConflict, "email_taken", "an account with this email already exists")
		default:
			h.internalError(w, "register failed", err)
		}
		return
	}

	httpjson.Write(w, http.StatusCreated, registerResponse{
		User:         toUserResponse(user),
		Organization: toOrganizationResponse(Membership{Organization: org, Role: RoleOwner}),
	})
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !h.decode(w, r, &req) {
		return
	}

	user, session, err := h.service.Login(r.Context(), req.Email, req.Password)
	if errors.Is(err, ErrInvalidCredentials) {
		httpjson.Error(w, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
		return
	}
	if err != nil {
		h.internalError(w, "login failed", err)
		return
	}

	if old, err := r.Cookie(SessionCookieName); err == nil {
		if err := h.service.Logout(r.Context(), old.Value); err != nil {
			h.logger.Warn("revoke previous session failed", "error", err)
		}
	}

	memberships, err := h.service.ListOrganizations(r.Context(), user.ID)
	if err != nil {
		h.internalError(w, "list organizations failed", err)
		return
	}

	h.setSessionCookie(w, session)
	httpjson.Write(w, http.StatusOK, toMeResponse(user, memberships))
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(SessionCookieName); err == nil {
		if err := h.service.Logout(r.Context(), cookie.Value); err != nil {
			h.internalError(w, "logout failed", err)
			return
		}
	}

	h.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		h.internalError(w, "me called without user in context", errors.New("missing user"))
		return
	}

	memberships, err := h.service.ListOrganizations(r.Context(), user.ID)
	if err != nil {
		h.internalError(w, "list organizations failed", err)
		return
	}

	httpjson.Write(w, http.StatusOK, toMeResponse(user, memberships))
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, session Session) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    session.Token,
		Path:     "/",
		Expires:  session.ExpiresAt,
		MaxAge:   int(time.Until(session.ExpiresAt).Seconds()),
		HttpOnly: true,
		Secure:   h.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	err := httpjson.Decode(w, r, dst)
	if err == nil {
		return true
	}

	var decodeErr *httpjson.DecodeError
	if errors.As(err, &decodeErr) {
		httpjson.Error(w, decodeErr.Status, "invalid_request", decodeErr.Message)
		return false
	}
	httpjson.Error(w, http.StatusBadRequest, "invalid_request", "invalid request body")
	return false
}

func (h *Handler) internalError(w http.ResponseWriter, msg string, err error) {
	h.logger.Error(msg, "error", err)
	httpjson.Error(w, http.StatusInternalServerError, "internal_error", "something went wrong")
}

func toUserResponse(user User) userResponse {
	return userResponse{ID: user.ID, Email: user.Email, CreatedAt: user.CreatedAt.UTC()}
}

func toOrganizationResponse(m Membership) organizationResponse {
	return organizationResponse{
		ID:        m.Organization.ID,
		Name:      m.Organization.Name,
		Role:      m.Role,
		CreatedAt: m.Organization.CreatedAt.UTC(),
	}
}

func toMeResponse(user User, memberships []Membership) meResponse {
	orgs := make([]organizationResponse, 0, len(memberships))
	for _, m := range memberships {
		orgs = append(orgs, toOrganizationResponse(m))
	}
	return meResponse{User: toUserResponse(user), Organizations: orgs}
}
