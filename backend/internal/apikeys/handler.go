package apikeys

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/paras1105tyagi/eventra/backend/internal/auth"
	"github.com/paras1105tyagi/eventra/backend/internal/httpjson"
)

type keyService interface {
	Create(ctx context.Context, orgID uuid.UUID, name string) (CreatedKey, error)
	List(ctx context.Context, orgID uuid.UUID) ([]APIKey, error)
	Revoke(ctx context.Context, orgID, keyID uuid.UUID) error
}

type Handler struct {
	service keyService
	logger  *slog.Logger
}

func NewHandler(service keyService, logger *slog.Logger) *Handler {
	return &Handler{service: service, logger: logger}
}

func (h *Handler) Routes() http.Handler {
	router := chi.NewRouter()
	router.Get("/", h.list)
	router.Post("/", h.create)
	router.Delete("/{keyID}", h.revoke)
	return router
}

type apiKeyResponse struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	Prefix    string     `json:"prefix"`
	CreatedAt time.Time  `json:"created_at"`
	RevokedAt *time.Time `json:"revoked_at"`
}

type createdKeyResponse struct {
	apiKeyResponse
	Key string `json:"key"`
}

type listResponse struct {
	APIKeys []apiKeyResponse `json:"api_keys"`
}

type createRequest struct {
	Name string `json:"name"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	membership, ok := h.membership(w, r)
	if !ok {
		return
	}

	keys, err := h.service.List(r.Context(), membership.Organization.ID)
	if err != nil {
		h.internalError(w, "list api keys failed", err)
		return
	}

	resp := listResponse{APIKeys: make([]apiKeyResponse, 0, len(keys))}
	for _, key := range keys {
		resp.APIKeys = append(resp.APIKeys, toResponse(key))
	}
	httpjson.Write(w, http.StatusOK, resp)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	membership, ok := h.requireOwner(w, r)
	if !ok {
		return
	}

	var req createRequest
	if err := httpjson.Decode(w, r, &req); err != nil {
		var decodeErr *httpjson.DecodeError
		if errors.As(err, &decodeErr) {
			httpjson.Error(w, decodeErr.Status, "invalid_request", decodeErr.Message)
			return
		}
		httpjson.Error(w, http.StatusBadRequest, "invalid_request", "invalid request body")
		return
	}

	created, err := h.service.Create(r.Context(), membership.Organization.ID, req.Name)
	if errors.Is(err, ErrInvalidName) {
		httpjson.Error(w, http.StatusBadRequest, "validation_failed", err.Error())
		return
	}
	if err != nil {
		h.internalError(w, "create api key failed", err)
		return
	}

	httpjson.Write(w, http.StatusCreated, createdKeyResponse{
		apiKeyResponse: toResponse(created.APIKey),
		Key:            created.Secret,
	})
}

func (h *Handler) revoke(w http.ResponseWriter, r *http.Request) {
	membership, ok := h.requireOwner(w, r)
	if !ok {
		return
	}

	keyID, err := uuid.Parse(chi.URLParam(r, "keyID"))
	if err != nil {
		httpjson.Error(w, http.StatusNotFound, "not_found", "api key not found")
		return
	}

	err = h.service.Revoke(r.Context(), membership.Organization.ID, keyID)
	if errors.Is(err, ErrNotFound) {
		httpjson.Error(w, http.StatusNotFound, "not_found", "api key not found")
		return
	}
	if err != nil {
		h.internalError(w, "revoke api key failed", err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) membership(w http.ResponseWriter, r *http.Request) (auth.Membership, bool) {
	membership, ok := auth.MembershipFromContext(r.Context())
	if !ok {
		h.internalError(w, "api key route called without membership in context", errors.New("missing membership"))
		return auth.Membership{}, false
	}
	return membership, true
}

func (h *Handler) requireOwner(w http.ResponseWriter, r *http.Request) (auth.Membership, bool) {
	membership, ok := h.membership(w, r)
	if !ok {
		return auth.Membership{}, false
	}
	if membership.Role != auth.RoleOwner {
		httpjson.Error(w, http.StatusForbidden, "forbidden", "only organization owners can manage api keys")
		return auth.Membership{}, false
	}
	return membership, true
}

func (h *Handler) internalError(w http.ResponseWriter, msg string, err error) {
	h.logger.Error(msg, "error", err)
	httpjson.Error(w, http.StatusInternalServerError, "internal_error", "something went wrong")
}

func toResponse(key APIKey) apiKeyResponse {
	resp := apiKeyResponse{
		ID:        key.ID,
		Name:      key.Name,
		Prefix:    key.Prefix,
		CreatedAt: key.CreatedAt.UTC(),
	}
	if key.RevokedAt != nil {
		revoked := key.RevokedAt.UTC()
		resp.RevokedAt = &revoked
	}
	return resp
}
