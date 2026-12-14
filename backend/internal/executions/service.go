package executions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
)

const StatusRunning = "running"

var ErrNotFound = errors.New("execution not found")

type Execution struct {
	ID              uuid.UUID
	EventID         uuid.UUID
	EventName       string
	WorkflowID      uuid.UUID
	WorkflowName    string
	WorkflowVersion int
	Status          string
	CreatedAt       time.Time
	FinishedAt      *time.Time
	ActionRuns      []ActionRun
}

type ActionRun struct {
	ID         uuid.UUID
	Position   int
	Type       string
	Config     json.RawMessage
	Status     string
	Attempts   int
	LastError  *string
	CreatedAt  time.Time
	FinishedAt *time.Time
}

type ListParams struct {
	Status  string
	EventID *uuid.UUID
	Before  *uuid.UUID
	Limit   int
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func ValidStatus(status string) bool {
	return status == StatusRunning || status == StatusSucceeded || status == StatusFailed
}

func (s *Service) List(ctx context.Context, orgID uuid.UUID, params ListParams) ([]Execution, error) {
	var status *string
	if params.Status != "" {
		status = &params.Status
	}

	rows, err := db.New(s.pool).ListExecutions(ctx, db.ListExecutionsParams{
		OrganizationID: orgID,
		Status:         status,
		EventID:        params.EventID,
		Before:         params.Before,
		RowLimit:       int32(params.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list executions: %w", err)
	}

	result := make([]Execution, 0, len(rows))
	for _, row := range rows {
		result = append(result, toExecution(db.GetExecutionRow(row)))
	}
	return result, nil
}

func (s *Service) Get(ctx context.Context, orgID, executionID uuid.UUID) (Execution, error) {
	queries := db.New(s.pool)

	row, err := queries.GetExecution(ctx, db.GetExecutionParams{OrganizationID: orgID, ID: executionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Execution{}, ErrNotFound
	}
	if err != nil {
		return Execution{}, fmt.Errorf("get execution: %w", err)
	}

	runs, err := queries.ListActionRuns(ctx, executionID)
	if err != nil {
		return Execution{}, fmt.Errorf("list action runs: %w", err)
	}

	execution := toExecution(row)
	execution.ActionRuns = make([]ActionRun, 0, len(runs))
	for _, run := range runs {
		execution.ActionRuns = append(execution.ActionRuns, ActionRun{
			ID:         run.ID,
			Position:   int(run.Position),
			Type:       run.Type,
			Config:     run.Config,
			Status:     run.Status,
			Attempts:   int(run.Attempts),
			LastError:  run.LastError,
			CreatedAt:  run.CreatedAt,
			FinishedAt: run.FinishedAt,
		})
	}
	return execution, nil
}

func toExecution(row db.GetExecutionRow) Execution {
	return Execution{
		ID:              row.ID,
		EventID:         row.EventID,
		EventName:       row.EventName,
		WorkflowID:      row.WorkflowID,
		WorkflowName:    row.WorkflowName,
		WorkflowVersion: int(row.WorkflowVersion),
		Status:          row.Status,
		CreatedAt:       row.CreatedAt,
		FinishedAt:      row.FinishedAt,
	}
}
