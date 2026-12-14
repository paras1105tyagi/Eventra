package organizations

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/paras1105tyagi/eventra/backend/internal/auth"
	"github.com/paras1105tyagi/eventra/backend/internal/httpjson"
)

type orgService interface {
	Rename(ctx context.Context, orgID uuid.UUID, name string) (Organization, error)
	Members(ctx context.Context, orgID uuid.UUID) ([]Member, error)
}

type Handler struct {
	service orgService
	logger  *slog.Logger
}

func NewHandler(service orgService, logger *slog.Logger) *Handler {
	return &Handler{service: service, logger: logger}
}

type organizationResponse struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

type memberResponse struct {
	UserID   uuid.UUID `json:"user_id"`
	Email    string    `json:"email"`
	Role     string    `json:"role"`
	JoinedAt time.Time `json:"joined_at"`
}

type membersResponse struct {
	Members []memberResponse `json:"members"`
}

type renameRequest struct {
	Name string `json:"name"`
}

func (h *Handler) Rename(w http.ResponseWriter, r *http.Request) {
	membership, ok := h.membership(w, r)
	if !ok {
		return
	}
	req, ok := httpjson.Decode[renameRequest](w, r)
	if !ok {
		return
	}

	org, err := h.service.Rename(r.Context(), membership.Organization.ID, req.Name)
	switch {
	case errors.Is(err, ErrInvalidName):
		httpjson.Error(w, http.StatusBadRequest, "validation_failed", err.Error())
		return
	case errors.Is(err, ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, "not_found", "organization not found")
		return
	case err != nil:
		h.internalError(w, "rename organization failed", err)
		return
	}

	httpjson.Write(w, http.StatusOK, organizationResponse{ID: org.ID, Name: org.Name, CreatedAt: org.CreatedAt.UTC()})
}

func (h *Handler) ListMembers(w http.ResponseWriter, r *http.Request) {
	membership, ok := h.membership(w, r)
	if !ok {
		return
	}

	members, err := h.service.Members(r.Context(), membership.Organization.ID)
	if err != nil {
		h.internalError(w, "list organization members failed", err)
		return
	}

	resp := membersResponse{Members: make([]memberResponse, 0, len(members))}
	for _, m := range members {
		resp.Members = append(resp.Members, memberResponse{UserID: m.UserID, Email: m.Email, Role: m.Role, JoinedAt: m.JoinedAt.UTC()})
	}
	httpjson.Write(w, http.StatusOK, resp)
}

func (h *Handler) membership(w http.ResponseWriter, r *http.Request) (auth.Membership, bool) {
	membership, ok := auth.MembershipFromContext(r.Context())
	if !ok {
		h.internalError(w, "organization route called without membership in context", errors.New("missing membership"))
		return auth.Membership{}, false
	}
	return membership, true
}

func (h *Handler) internalError(w http.ResponseWriter, msg string, err error) {
	h.logger.Error(msg, "error", err)
	httpjson.Error(w, http.StatusInternalServerError, "internal_error", "something went wrong")
}
