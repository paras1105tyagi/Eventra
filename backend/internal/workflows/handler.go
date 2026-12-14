package workflows

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/paras1105tyagi/eventra/backend/internal/auth"
	"github.com/paras1105tyagi/eventra/backend/internal/httpjson"
)

type workflowService interface {
	Create(ctx context.Context, orgID, userID uuid.UUID, in Input) (Workflow, error)
	Update(ctx context.Context, orgID, userID, workflowID uuid.UUID, in Input) (Workflow, error)
	Activate(ctx context.Context, orgID, workflowID uuid.UUID, version int) (Workflow, error)
	Get(ctx context.Context, orgID, workflowID uuid.UUID) (Workflow, error)
	List(ctx context.Context, orgID uuid.UUID) ([]Workflow, error)
	ListVersions(ctx context.Context, orgID, workflowID uuid.UUID) ([]Version, error)
	SetEnabled(ctx context.Context, orgID, workflowID uuid.UUID, enabled bool) (Workflow, error)
	Archive(ctx context.Context, orgID, workflowID uuid.UUID) error
}

type Handler struct {
	service workflowService
	logger  *slog.Logger
}

func NewHandler(service workflowService, logger *slog.Logger) *Handler {
	return &Handler{service: service, logger: logger}
}

func (h *Handler) Routes() http.Handler {
	router := chi.NewRouter()
	router.Get("/", h.list)
	router.Get("/{workflowID}", h.get)
	router.Get("/{workflowID}/versions", h.listVersions)

	router.Group(func(r chi.Router) {
		r.Use(auth.RequireOwner)
		r.Post("/", h.create)
		r.Put("/{workflowID}", h.update)
		r.Patch("/{workflowID}", h.setEnabled)
		r.Delete("/{workflowID}", h.archive)
		r.Post("/{workflowID}/versions/{version}/activate", h.activate)
	})

	return router
}

type workflowRequest struct {
	Name      string   `json:"name"`
	EventName string   `json:"event_name"`
	Actions   []Action `json:"actions"`
}

type enabledRequest struct {
	Enabled *bool `json:"enabled"`
}

type versionResponse struct {
	ID        uuid.UUID  `json:"id"`
	Version   int        `json:"version"`
	EventName string     `json:"event_name"`
	Actions   []Action   `json:"actions"`
	CreatedBy *uuid.UUID `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
}

type workflowResponse struct {
	ID            uuid.UUID       `json:"id"`
	Name          string          `json:"name"`
	Enabled       bool            `json:"enabled"`
	ActiveVersion versionResponse `json:"active_version"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

type listResponse struct {
	Workflows []workflowResponse `json:"workflows"`
}

type versionsResponse struct {
	Versions []versionResponse `json:"versions"`
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	orgID, userID, ok := h.caller(w, r)
	if !ok {
		return
	}

	req, ok := httpjson.Decode[workflowRequest](w, r)
	if !ok {
		return
	}

	workflow, err := h.service.Create(r.Context(), orgID, userID, toInput(req))
	if err != nil {
		h.writeError(w, "create workflow failed", err)
		return
	}
	httpjson.Write(w, http.StatusCreated, toResponse(workflow))
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	orgID, userID, ok := h.caller(w, r)
	if !ok {
		return
	}
	workflowID, ok := parseWorkflowID(w, r)
	if !ok {
		return
	}

	req, ok := httpjson.Decode[workflowRequest](w, r)
	if !ok {
		return
	}

	workflow, err := h.service.Update(r.Context(), orgID, userID, workflowID, toInput(req))
	if err != nil {
		h.writeError(w, "update workflow failed", err)
		return
	}
	httpjson.Write(w, http.StatusOK, toResponse(workflow))
}

func (h *Handler) setEnabled(w http.ResponseWriter, r *http.Request) {
	orgID, _, ok := h.caller(w, r)
	if !ok {
		return
	}
	workflowID, ok := parseWorkflowID(w, r)
	if !ok {
		return
	}

	req, ok := httpjson.Decode[enabledRequest](w, r)
	if !ok {
		return
	}
	if req.Enabled == nil {
		httpjson.Error(w, http.StatusBadRequest, "validation_failed", "enabled: is required")
		return
	}

	workflow, err := h.service.SetEnabled(r.Context(), orgID, workflowID, *req.Enabled)
	if err != nil {
		h.writeError(w, "set workflow enabled failed", err)
		return
	}
	httpjson.Write(w, http.StatusOK, toResponse(workflow))
}

func (h *Handler) archive(w http.ResponseWriter, r *http.Request) {
	orgID, _, ok := h.caller(w, r)
	if !ok {
		return
	}
	workflowID, ok := parseWorkflowID(w, r)
	if !ok {
		return
	}

	if err := h.service.Archive(r.Context(), orgID, workflowID); err != nil {
		h.writeError(w, "archive workflow failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) activate(w http.ResponseWriter, r *http.Request) {
	orgID, _, ok := h.caller(w, r)
	if !ok {
		return
	}
	workflowID, ok := parseWorkflowID(w, r)
	if !ok {
		return
	}

	version, err := strconv.ParseInt(chi.URLParam(r, "version"), 10, 32)
	if err != nil || version < 1 || version > math.MaxInt32 {
		httpjson.Error(w, http.StatusNotFound, "not_found", "workflow version not found")
		return
	}

	workflow, err := h.service.Activate(r.Context(), orgID, workflowID, int(version))
	if err != nil {
		h.writeError(w, "activate workflow version failed", err)
		return
	}
	httpjson.Write(w, http.StatusOK, toResponse(workflow))
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	orgID, _, ok := h.caller(w, r)
	if !ok {
		return
	}
	workflowID, ok := parseWorkflowID(w, r)
	if !ok {
		return
	}

	workflow, err := h.service.Get(r.Context(), orgID, workflowID)
	if err != nil {
		h.writeError(w, "get workflow failed", err)
		return
	}
	httpjson.Write(w, http.StatusOK, toResponse(workflow))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	orgID, _, ok := h.caller(w, r)
	if !ok {
		return
	}

	workflows, err := h.service.List(r.Context(), orgID)
	if err != nil {
		h.writeError(w, "list workflows failed", err)
		return
	}

	resp := listResponse{Workflows: make([]workflowResponse, 0, len(workflows))}
	for _, workflow := range workflows {
		resp.Workflows = append(resp.Workflows, toResponse(workflow))
	}
	httpjson.Write(w, http.StatusOK, resp)
}

func (h *Handler) listVersions(w http.ResponseWriter, r *http.Request) {
	orgID, _, ok := h.caller(w, r)
	if !ok {
		return
	}
	workflowID, ok := parseWorkflowID(w, r)
	if !ok {
		return
	}

	versions, err := h.service.ListVersions(r.Context(), orgID, workflowID)
	if err != nil {
		h.writeError(w, "list workflow versions failed", err)
		return
	}

	resp := versionsResponse{Versions: make([]versionResponse, 0, len(versions))}
	for _, version := range versions {
		resp.Versions = append(resp.Versions, toVersionResponse(version))
	}
	httpjson.Write(w, http.StatusOK, resp)
}

func (h *Handler) caller(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	membership, ok := auth.MembershipFromContext(r.Context())
	user, userOK := auth.UserFromContext(r.Context())
	if !ok || !userOK {
		h.logger.Error("workflow route called without user or membership in context")
		httpjson.Error(w, http.StatusInternalServerError, "internal_error", "something went wrong")
		return uuid.Nil, uuid.Nil, false
	}
	return membership.Organization.ID, user.ID, true
}

func (h *Handler) writeError(w http.ResponseWriter, msg string, err error) {
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		httpjson.Error(w, http.StatusBadRequest, "validation_failed", validationErr.Error())
	case errors.Is(err, ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, "not_found", "workflow not found")
	case errors.Is(err, ErrVersionNotFound):
		httpjson.Error(w, http.StatusNotFound, "not_found", "workflow version not found")
	default:
		h.logger.Error(msg, "error", err)
		httpjson.Error(w, http.StatusInternalServerError, "internal_error", "something went wrong")
	}
}

func parseWorkflowID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	workflowID, err := uuid.Parse(chi.URLParam(r, "workflowID"))
	if err != nil {
		httpjson.Error(w, http.StatusNotFound, "not_found", "workflow not found")
		return uuid.Nil, false
	}
	return workflowID, true
}

func toInput(req workflowRequest) Input {
	return Input{Name: req.Name, EventName: req.EventName, Actions: req.Actions}
}

func toVersionResponse(version Version) versionResponse {
	actions := version.Actions
	if actions == nil {
		actions = []Action{}
	}
	return versionResponse{
		ID:        version.ID,
		Version:   version.Number,
		EventName: version.EventName,
		Actions:   actions,
		CreatedBy: version.CreatedBy,
		CreatedAt: version.CreatedAt.UTC(),
	}
}

func toResponse(workflow Workflow) workflowResponse {
	return workflowResponse{
		ID:            workflow.ID,
		Name:          workflow.Name,
		Enabled:       workflow.Enabled,
		ActiveVersion: toVersionResponse(workflow.ActiveVersion),
		CreatedAt:     workflow.CreatedAt.UTC(),
		UpdatedAt:     workflow.UpdatedAt.UTC(),
	}
}
