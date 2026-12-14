package executions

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

	"github.com/paras1105tyagi/eventra/backend/internal/auth"
	"github.com/paras1105tyagi/eventra/backend/internal/httpjson"
)

const (
	defaultListLimit = 50
	maxListLimit     = 100
)

type executionService interface {
	List(ctx context.Context, orgID uuid.UUID, params ListParams) ([]Execution, error)
	Get(ctx context.Context, orgID, executionID uuid.UUID) (Execution, error)
	Retry(ctx context.Context, orgID, executionID uuid.UUID) (Execution, error)
}

type Handler struct {
	service executionService
	logger  *slog.Logger
}

func NewHandler(service executionService, logger *slog.Logger) *Handler {
	return &Handler{service: service, logger: logger}
}

func (h *Handler) Routes() http.Handler {
	router := chi.NewRouter()
	router.Get("/", h.list)
	router.Get("/{executionID}", h.get)
	router.With(auth.RequireOwner).Post("/{executionID}/retry", h.retry)
	return router
}

type actionRunResponse struct {
	ID            uuid.UUID         `json:"id"`
	Position      int               `json:"position"`
	Type          string            `json:"type"`
	Config        json.RawMessage   `json:"config"`
	Status        string            `json:"status"`
	Attempts      int               `json:"attempts"`
	MaxAttempts   int               `json:"max_attempts"`
	NextAttemptAt *time.Time        `json:"next_attempt_at"`
	LastError     *string           `json:"last_error"`
	CreatedAt     time.Time         `json:"created_at"`
	FinishedAt    *time.Time        `json:"finished_at"`
	History       []attemptResponse `json:"history"`
}

type attemptResponse struct {
	Attempt    int       `json:"attempt"`
	Status     string    `json:"status"`
	Error      *string   `json:"error"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
}

type executionResponse struct {
	ID              uuid.UUID           `json:"id"`
	EventID         uuid.UUID           `json:"event_id"`
	EventName       string              `json:"event_name"`
	WorkflowID      uuid.UUID           `json:"workflow_id"`
	WorkflowName    string              `json:"workflow_name"`
	WorkflowVersion int                 `json:"workflow_version"`
	Status          string              `json:"status"`
	CreatedAt       time.Time           `json:"created_at"`
	FinishedAt      *time.Time          `json:"finished_at"`
	ActionRuns      []actionRunResponse `json:"action_runs,omitempty"`
}

type listResponse struct {
	Executions []executionResponse `json:"executions"`
	NextCursor *uuid.UUID          `json:"next_cursor"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	membership, ok := auth.MembershipFromContext(r.Context())
	if !ok {
		h.internalError(w, "list executions called without membership", errors.New("missing membership"))
		return
	}

	params, ok := parseListParams(w, r)
	if !ok {
		return
	}

	limit := params.Limit
	params.Limit = limit + 1
	executions, err := h.service.List(r.Context(), membership.Organization.ID, params)
	if err != nil {
		h.internalError(w, "list executions failed", err)
		return
	}

	resp := listResponse{Executions: make([]executionResponse, 0, len(executions))}
	if len(executions) > limit {
		executions = executions[:limit]
		next := executions[limit-1].ID
		resp.NextCursor = &next
	}
	for _, execution := range executions {
		resp.Executions = append(resp.Executions, toResponse(execution))
	}
	httpjson.Write(w, http.StatusOK, resp)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	membership, ok := auth.MembershipFromContext(r.Context())
	if !ok {
		h.internalError(w, "get execution called without membership", errors.New("missing membership"))
		return
	}

	executionID, err := uuid.Parse(chi.URLParam(r, "executionID"))
	if err != nil {
		httpjson.Error(w, http.StatusNotFound, "not_found", "execution not found")
		return
	}

	execution, err := h.service.Get(r.Context(), membership.Organization.ID, executionID)
	if errors.Is(err, ErrNotFound) {
		httpjson.Error(w, http.StatusNotFound, "not_found", "execution not found")
		return
	}
	if err != nil {
		h.internalError(w, "get execution failed", err)
		return
	}
	httpjson.Write(w, http.StatusOK, toDetailResponse(execution))
}

func (h *Handler) retry(w http.ResponseWriter, r *http.Request) {
	membership, ok := auth.MembershipFromContext(r.Context())
	if !ok {
		h.internalError(w, "retry execution called without membership", errors.New("missing membership"))
		return
	}

	executionID, err := uuid.Parse(chi.URLParam(r, "executionID"))
	if err != nil {
		httpjson.Error(w, http.StatusNotFound, "not_found", "execution not found")
		return
	}

	execution, err := h.service.Retry(r.Context(), membership.Organization.ID, executionID)
	switch {
	case errors.Is(err, ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, "not_found", "execution not found")
	case errors.Is(err, ErrNotRetryable):
		httpjson.Error(w, http.StatusConflict, "not_retryable", err.Error())
	case err != nil:
		h.internalError(w, "retry execution failed", err)
	default:
		httpjson.Write(w, http.StatusAccepted, toDetailResponse(execution))
	}
}

func toDetailResponse(execution Execution) executionResponse {
	resp := toResponse(execution)
	resp.ActionRuns = make([]actionRunResponse, 0, len(execution.ActionRuns))
	for _, run := range execution.ActionRuns {
		history := make([]attemptResponse, 0, len(run.History))
		for _, a := range run.History {
			history = append(history, attemptResponse{
				Attempt:    a.Number,
				Status:     a.Status,
				Error:      a.Error,
				StartedAt:  a.StartedAt.UTC(),
				FinishedAt: a.FinishedAt.UTC(),
			})
		}

		var nextAttemptAt *time.Time
		if run.Status == StatusPending {
			nextAttemptAt = utc(&run.NextAttemptAt)
		}

		resp.ActionRuns = append(resp.ActionRuns, actionRunResponse{
			ID:            run.ID,
			Position:      run.Position,
			Type:          run.Type,
			Config:        run.Config,
			Status:        run.Status,
			Attempts:      run.Attempts,
			MaxAttempts:   run.MaxAttempts,
			NextAttemptAt: nextAttemptAt,
			LastError:     run.LastError,
			CreatedAt:     run.CreatedAt.UTC(),
			FinishedAt:    utc(run.FinishedAt),
			History:       history,
		})
	}
	return resp
}

func parseListParams(w http.ResponseWriter, r *http.Request) (ListParams, bool) {
	query := r.URL.Query()
	params := ListParams{Status: query.Get("status"), Limit: defaultListLimit}

	if params.Status != "" && !ValidStatus(params.Status) {
		httpjson.Error(w, http.StatusBadRequest, "invalid_request", "status must be running, succeeded or failed")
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

	before, err := optionalUUID(query.Get("cursor"))
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, "invalid_request", "cursor is invalid")
		return ListParams{}, false
	}
	params.Before = before

	eventID, err := optionalUUID(query.Get("event_id"))
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, "invalid_request", "event_id is invalid")
		return ListParams{}, false
	}
	params.EventID = eventID

	return params, true
}

func optionalUUID(raw string) (*uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

func (h *Handler) internalError(w http.ResponseWriter, msg string, err error) {
	h.logger.Error(msg, "error", err)
	httpjson.Error(w, http.StatusInternalServerError, "internal_error", "something went wrong")
}

func toResponse(execution Execution) executionResponse {
	return executionResponse{
		ID:              execution.ID,
		EventID:         execution.EventID,
		EventName:       execution.EventName,
		WorkflowID:      execution.WorkflowID,
		WorkflowName:    execution.WorkflowName,
		WorkflowVersion: execution.WorkflowVersion,
		Status:          execution.Status,
		CreatedAt:       execution.CreatedAt.UTC(),
		FinishedAt:      utc(execution.FinishedAt),
	}
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}
