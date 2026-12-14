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

type authService interface {
	Register(ctx context.Context, in RegisterInput) (User, Organization, error)
}

type Handler struct {
	service authService
	logger  *slog.Logger
}

func NewHandler(service authService, logger *slog.Logger) *Handler {
	return &Handler{service: service, logger: logger}
}

func (h *Handler) Routes() http.Handler {
	router := chi.NewRouter()
	router.Post("/register", h.register)
	return router
}

type registerRequest struct {
	Email            string `json:"email"`
	Password         string `json:"password"`
	OrganizationName string `json:"organization_name"`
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

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := httpjson.Decode(w, r, &req); err != nil {
		var decodeErr *httpjson.DecodeError
		if errors.As(err, &decodeErr) {
			httpjson.Error(w, decodeErr.Status, "invalid_request", decodeErr.Message)
			return
		}
		httpjson.Error(w, http.StatusBadRequest, "invalid_request", "invalid request body")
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
			h.logger.Error("register failed", "error", err)
			httpjson.Error(w, http.StatusInternalServerError, "internal_error", "something went wrong")
		}
		return
	}

	httpjson.Write(w, http.StatusCreated, registerResponse{
		User: userResponse{ID: user.ID, Email: user.Email, CreatedAt: user.CreatedAt},
		Organization: organizationResponse{
			ID:        org.ID,
			Name:      org.Name,
			Role:      RoleOwner,
			CreatedAt: org.CreatedAt,
		},
	})
}
