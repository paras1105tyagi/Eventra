package stats

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
)

type Range struct {
	Name   string
	Length time.Duration
	Step   time.Duration
}

var ranges = map[string]Range{
	"1h":  {Name: "1h", Length: time.Hour, Step: time.Minute},
	"24h": {Name: "24h", Length: 24 * time.Hour, Step: time.Hour},
	"7d":  {Name: "7d", Length: 7 * 24 * time.Hour, Step: 6 * time.Hour},
}

const DefaultRange = "24h"

func ParseRange(name string) (Range, bool) {
	if name == "" {
		name = DefaultRange
	}
	r, ok := ranges[name]
	return r, ok
}

type Totals struct {
	Events     int64
	Executions int64
	Succeeded  int64
	Failed     int64
	Running    int64
}

type ActionTotals struct {
	FirstTry   int64
	Recovered  int64
	Failed     int64
	InProgress int64
}

type Point struct {
	Start     time.Time
	Succeeded int64
	Failed    int64
	Running   int64
}

type WorkflowStat struct {
	ID        uuid.UUID
	Name      string
	Total     int64
	Succeeded int64
	Failed    int64
}

type FailingAction struct {
	Type      string
	Target    string
	Failures  int64
	LastError string
}

type OrganizationStat struct {
	ID          uuid.UUID
	Name        string
	CreatedAt   time.Time
	Members     int64
	Events      int64
	Executions  int64
	Succeeded   int64
	Failed      int64
	Running     int64
	LastEventAt *time.Time
}

type Overview struct {
	Range          Range
	Totals         Totals
	Actions        ActionTotals
	Series         []Point
	Workflows      []WorkflowStat
	FailingActions []FailingAction
	Organizations  []OrganizationStat
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) Organization(ctx context.Context, orgID uuid.UUID, r Range) (Overview, error) {
	overview, err := s.common(ctx, &orgID, r)
	if err != nil {
		return Overview{}, err
	}

	queries := db.New(s.pool)
	seconds := r.Length.Seconds()

	workflows, err := queries.WorkflowStats(ctx, db.WorkflowStatsParams{OrganizationID: orgID, RangeSeconds: seconds})
	if err != nil {
		return Overview{}, fmt.Errorf("workflow stats: %w", err)
	}
	overview.Workflows = make([]WorkflowStat, 0, len(workflows))
	for _, w := range workflows {
		overview.Workflows = append(overview.Workflows, WorkflowStat(w))
	}

	failing, err := queries.FailingActions(ctx, db.FailingActionsParams{OrganizationID: orgID, RangeSeconds: seconds})
	if err != nil {
		return Overview{}, fmt.Errorf("failing actions: %w", err)
	}
	overview.FailingActions = make([]FailingAction, 0, len(failing))
	for _, f := range failing {
		overview.FailingActions = append(overview.FailingActions, FailingAction(f))
	}
	return overview, nil
}

func (s *Service) Platform(ctx context.Context, r Range) (Overview, error) {
	overview, err := s.common(ctx, nil, r)
	if err != nil {
		return Overview{}, err
	}

	rows, err := db.New(s.pool).OrganizationStats(ctx, r.Length.Seconds())
	if err != nil {
		return Overview{}, fmt.Errorf("organization stats: %w", err)
	}
	overview.Organizations = make([]OrganizationStat, 0, len(rows))
	for _, row := range rows {
		var lastEventAt *time.Time
		if t, ok := row.LastEventAt.(time.Time); ok {
			lastEventAt = &t
		}
		overview.Organizations = append(overview.Organizations, OrganizationStat{
			ID:          row.ID,
			Name:        row.Name,
			CreatedAt:   row.CreatedAt,
			Members:     row.Members,
			Events:      row.Events,
			Executions:  row.Executions,
			Succeeded:   row.Succeeded,
			Failed:      row.Failed,
			Running:     row.Running,
			LastEventAt: lastEventAt,
		})
	}
	return overview, nil
}

func (s *Service) common(ctx context.Context, orgID *uuid.UUID, r Range) (Overview, error) {
	queries := db.New(s.pool)
	seconds := r.Length.Seconds()

	totals, err := queries.ExecutionTotals(ctx, db.ExecutionTotalsParams{RangeSeconds: seconds, OrganizationID: orgID})
	if err != nil {
		return Overview{}, fmt.Errorf("execution totals: %w", err)
	}
	events, err := queries.EventCount(ctx, db.EventCountParams{RangeSeconds: seconds, OrganizationID: orgID})
	if err != nil {
		return Overview{}, fmt.Errorf("event count: %w", err)
	}
	actions, err := queries.ActionTotals(ctx, db.ActionTotalsParams{RangeSeconds: seconds, OrganizationID: orgID})
	if err != nil {
		return Overview{}, fmt.Errorf("action totals: %w", err)
	}
	series, err := queries.ExecutionSeries(ctx, db.ExecutionSeriesParams{
		StepSeconds:    r.Step.Seconds(),
		RangeSeconds:   seconds,
		OrganizationID: orgID,
	})
	if err != nil {
		return Overview{}, fmt.Errorf("execution series: %w", err)
	}

	points := make([]Point, 0, len(series))
	for _, p := range series {
		points = append(points, Point{Start: p.BucketStart, Succeeded: p.Succeeded, Failed: p.Failed, Running: p.Running})
	}

	return Overview{
		Range: r,
		Totals: Totals{
			Events:     events,
			Executions: totals.Total,
			Succeeded:  totals.Succeeded,
			Failed:     totals.Failed,
			Running:    totals.Running,
		},
		Actions: ActionTotals(actions),
		Series:  points,
	}, nil
}
