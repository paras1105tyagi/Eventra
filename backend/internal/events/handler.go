package events

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/paras1105tyagi/eventra/backend/internal/apikeys"
	"github.com/paras1105tyagi/eventra/backend/internal/auth"
	"github.com/paras1105tyagi/eventra/backend/internal/httpjson"
)

const (
	maxIngestBodyBytes = 256 << 10
	defaultListLimit   = 50
	maxListLimit       = 100
)

type eventService interface {
	Ingest(ctx context.Context, in IngestInput) (Event, bool, error)
	List(ctx context.Context, orgID uuid.UUID, params ListParams) ([]Event, error)
	Get(ctx context.Context, orgID, eventID uuid.UUID) (Event, error)
}

type Handler struct {
	service eventService
	logger  *slog.Logger
}

func NewHandler(service eventService, logger *slog.Logger) *Handler {
	return &Handler{service: service, logger: logger}
}

func (h *Handler) IngestRoutes() http.Handler {
	router := chi.NewRouter()
	router.Post("/", h.ingest)
	return router
}

func (h *Handler) OrgRoutes() http.Handler {
	router := chi.NewRouter()
	router.Get("/", h.list)
	router.Get("/{eventID}", h.get)
	return router
}

type ingestRequest struct {
	EventName string          `json:"event_name"`
	Payload   json.RawMessage `json:"payload"`
}

type eventResponse struct {
	ID             uuid.UUID       `json:"id"`
	EventName      string          `json:"event_name"`
	Payload        json.RawMessage `json:"payload,omitempty"`
	IdempotencyKey *string         `json:"idempotency_key,omitempty"`
	ReceivedAt     time.Time       `json:"received_at"`
}

type listResponse struct {
	Events     []eventResponse `json:"events"`
	NextCursor *uuid.UUID      `json:"next_cursor"`
}

func (h *Handler) ingest(w http.ResponseWriter, r *http.Request) {
	principal, ok := apikeys.PrincipalFromContext(r.Context())
	if !ok {
		h.internalError(w, "ingest called without api key principal", errors.New("missing principal"))
		return
	}

	req, ok := httpjson.DecodeWithLimit[ingestRequest](w, r, maxIngestBodyBytes)
	if !ok {
		return
	}

	event, created, err := h.service.Ingest(r.Context(), IngestInput{
		OrganizationID: principal.OrganizationID,
		APIKeyID:       principal.KeyID,
		EventName:      req.EventName,
		Payload:        req.Payload,
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		httpjson.Error(w, http.StatusBadRequest, "validation_failed", validationErr.Error())
		return
	case errors.Is(err, ErrIdempotencyConflict):
		httpjson.Error(w, http.StatusConflict, "idempotency_conflict", err.Error())
		return
	case err != nil:
		h.internalError(w, "ingest event failed", err)
		return
	}

	status, result := http.StatusAccepted, "created"
	if !created {
		status, result = http.StatusOK, "duplicate"
	}
	ingestedTotal.WithLabelValues(result).Inc()
	httpjson.Write(w, status, toResponse(event))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	membership, ok := auth.MembershipFromContext(r.Context())
	if !ok {
		h.internalError(w, "list events called without membership", errors.New("missing membership"))
		return
	}

	params, ok := parseListParams(w, r)
	if !ok {
		return
	}

	limit := params.Limit
	params.Limit = limit + 1
	events, err := h.service.List(r.Context(), membership.Organization.ID, params)
	if err != nil {
		h.internalError(w, "list events failed", err)
		return
	}

	resp := listResponse{Events: make([]eventResponse, 0, len(events))}
	if len(events) > limit {
		events = events[:limit]
		next := events[limit-1].ID
		resp.NextCursor = &next
	}
	for _, event := range events {
		resp.Events = append(resp.Events, toResponse(event))
	}
	httpjson.Write(w, http.StatusOK, resp)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	membership, ok := auth.MembershipFromContext(r.Context())
	if !ok {
		h.internalError(w, "get event called without membership", errors.New("missing membership"))
		return
	}

	eventID, err := uuid.Parse(chi.URLParam(r, "eventID"))
	if err != nil {
		httpjson.Error(w, http.StatusNotFound, "not_found", "event not found")
		return
	}

	event, err := h.service.Get(r.Context(), membership.Organization.ID, eventID)
	if errors.Is(err, ErrNotFound) {
		httpjson.Error(w, http.StatusNotFound, "not_found", "event not found")
		return
	}
	if err != nil {
		h.internalError(w, "get event failed", err)
		return
	}

	httpjson.Write(w, http.StatusOK, toResponse(event))
}

func parseListParams(w http.ResponseWriter, r *http.Request) (ListParams, bool) {
	query := r.URL.Query()
	params := ListParams{EventName: query.Get("event_name"), Limit: defaultListLimit}

	if params.EventName != "" && !ValidEventName(params.EventName) {
		httpjson.Error(w, http.StatusBadRequest, "invalid_request", "event_name is invalid")
		return ListParams{}, false
	}

	if raw := query.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > maxListLimit {
			httpjson.Error(w, http.StatusBadRequest, "invalid_request", "limit must be between 1 and 100")
			return ListParams{}, false
		}
		params.Limit = limit
	}

	if raw := query.Get("cursor"); raw != "" {
		cursor, err := uuid.Parse(raw)
		if err != nil {
			httpjson.Error(w, http.StatusBadRequest, "invalid_request", "cursor is invalid")
			return ListParams{}, false
		}
		params.Before = &cursor
	}

	return params, true
}

func (h *Handler) internalError(w http.ResponseWriter, msg string, err error) {
	h.logger.Error(msg, "error", err)
	httpjson.Error(w, http.StatusInternalServerError, "internal_error", "something went wrong")
}

func toResponse(event Event) eventResponse {
	return eventResponse{
		ID:             event.ID,
		EventName:      event.EventName,
		Payload:        event.Payload,
		IdempotencyKey: event.IdempotencyKey,
		ReceivedAt:     event.ReceivedAt.UTC(),
	}
}
