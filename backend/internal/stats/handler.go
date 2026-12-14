package stats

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

type statsService interface {
	Organization(ctx context.Context, orgID uuid.UUID, r Range) (Overview, error)
	Platform(ctx context.Context, r Range) (Overview, error)
}

type Handler struct {
	service statsService
	logger  *slog.Logger
}

func NewHandler(service statsService, logger *slog.Logger) *Handler {
	return &Handler{service: service, logger: logger}
}

func (h *Handler) OrgRoutes() http.Handler {
	router := chi.NewRouter()
	router.Get("/", h.organization)
	return router
}

func (h *Handler) AdminRoutes() http.Handler {
	router := chi.NewRouter()
	router.Get("/stats", h.platform)
	return router
}

type totalsResponse struct {
	Events      int64    `json:"events"`
	Executions  int64    `json:"executions"`
	Succeeded   int64    `json:"succeeded"`
	Failed      int64    `json:"failed"`
	Running     int64    `json:"running"`
	SuccessRate *float64 `json:"success_rate"`
}

type actionsResponse struct {
	FirstTry   int64 `json:"first_try"`
	Recovered  int64 `json:"recovered"`
	Failed     int64 `json:"failed"`
	InProgress int64 `json:"in_progress"`
}

type pointResponse struct {
	Start     time.Time `json:"start"`
	Succeeded int64     `json:"succeeded"`
	Failed    int64     `json:"failed"`
	Running   int64     `json:"running"`
}

type workflowResponse struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Total     int64     `json:"total"`
	Succeeded int64     `json:"succeeded"`
	Failed    int64     `json:"failed"`
}

type failingActionResponse struct {
	Type      string `json:"type"`
	Target    string `json:"target"`
	Failures  int64  `json:"failures"`
	LastError string `json:"last_error"`
}

type organizationResponse struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	CreatedAt   time.Time  `json:"created_at"`
	Members     int64      `json:"members"`
	Events      int64      `json:"events"`
	Executions  int64      `json:"executions"`
	Succeeded   int64      `json:"succeeded"`
	Failed      int64      `json:"failed"`
	Running     int64      `json:"running"`
	SuccessRate *float64   `json:"success_rate"`
	LastEventAt *time.Time `json:"last_event_at"`
}

type overviewResponse struct {
	Range       string          `json:"range"`
	StepSeconds int64           `json:"step_seconds"`
	Totals      totalsResponse  `json:"totals"`
	Actions     actionsResponse `json:"actions"`
	Series      []pointResponse `json:"series"`
}

type orgOverviewResponse struct {
	overviewResponse
	Workflows      []workflowResponse      `json:"workflows"`
	FailingActions []failingActionResponse `json:"failing_actions"`
}

type platformOverviewResponse struct {
	overviewResponse
	Organizations []organizationResponse `json:"organizations"`
}

func (h *Handler) organization(w http.ResponseWriter, r *http.Request) {
	membership, ok := auth.MembershipFromContext(r.Context())
	if !ok {
		h.internalError(w, "stats called without membership", errors.New("missing membership"))
		return
	}
	rng, ok := parseRange(w, r)
	if !ok {
		return
	}

	overview, err := h.service.Organization(r.Context(), membership.Organization.ID, rng)
	if err != nil {
		h.internalError(w, "organization stats failed", err)
		return
	}

	resp := orgOverviewResponse{overviewResponse: toResponse(overview)}
	resp.Workflows = make([]workflowResponse, 0, len(overview.Workflows))
	for _, wf := range overview.Workflows {
		resp.Workflows = append(resp.Workflows, workflowResponse(wf))
	}
	resp.FailingActions = make([]failingActionResponse, 0, len(overview.FailingActions))
	for _, f := range overview.FailingActions {
		resp.FailingActions = append(resp.FailingActions, failingActionResponse(f))
	}
	httpjson.Write(w, http.StatusOK, resp)
}

func (h *Handler) platform(w http.ResponseWriter, r *http.Request) {
	rng, ok := parseRange(w, r)
	if !ok {
		return
	}

	overview, err := h.service.Platform(r.Context(), rng)
	if err != nil {
		h.internalError(w, "platform stats failed", err)
		return
	}

	resp := platformOverviewResponse{overviewResponse: toResponse(overview)}
	resp.Organizations = make([]organizationResponse, 0, len(overview.Organizations))
	for _, o := range overview.Organizations {
		var lastEventAt *time.Time
		if o.LastEventAt != nil {
			t := o.LastEventAt.UTC()
			lastEventAt = &t
		}
		resp.Organizations = append(resp.Organizations, organizationResponse{
			ID:          o.ID,
			Name:        o.Name,
			CreatedAt:   o.CreatedAt.UTC(),
			Members:     o.Members,
			Events:      o.Events,
			Executions:  o.Executions,
			Succeeded:   o.Succeeded,
			Failed:      o.Failed,
			Running:     o.Running,
			SuccessRate: successRate(o.Succeeded, o.Failed),
			LastEventAt: lastEventAt,
		})
	}
	httpjson.Write(w, http.StatusOK, resp)
}

func parseRange(w http.ResponseWriter, r *http.Request) (Range, bool) {
	rng, ok := ParseRange(r.URL.Query().Get("range"))
	if !ok {
		httpjson.Error(w, http.StatusBadRequest, "invalid_request", "range must be 1h, 24h or 7d")
		return Range{}, false
	}
	return rng, true
}

func successRate(succeeded, failed int64) *float64 {
	finished := succeeded + failed
	if finished == 0 {
		return nil
	}
	rate := float64(succeeded) / float64(finished)
	return &rate
}

func toResponse(o Overview) overviewResponse {
	series := make([]pointResponse, 0, len(o.Series))
	for _, p := range o.Series {
		series = append(series, pointResponse{Start: p.Start.UTC(), Succeeded: p.Succeeded, Failed: p.Failed, Running: p.Running})
	}
	return overviewResponse{
		Range:       o.Range.Name,
		StepSeconds: int64(o.Range.Step.Seconds()),
		Totals: totalsResponse{
			Events:      o.Totals.Events,
			Executions:  o.Totals.Executions,
			Succeeded:   o.Totals.Succeeded,
			Failed:      o.Totals.Failed,
			Running:     o.Totals.Running,
			SuccessRate: successRate(o.Totals.Succeeded, o.Totals.Failed),
		},
		Actions: actionsResponse(o.Actions),
		Series:  series,
	}
}

func (h *Handler) internalError(w http.ResponseWriter, msg string, err error) {
	h.logger.Error(msg, "error", err)
	httpjson.Error(w, http.StatusInternalServerError, "internal_error", "something went wrong")
}
