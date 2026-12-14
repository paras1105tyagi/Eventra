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

var (
	ErrNotFound     = errors.New("execution not found")
	ErrNotRetryable = errors.New("only failed executions can be retried")
)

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
	ID            uuid.UUID
	Position      int
	Type          string
	Config        json.RawMessage
	Status        string
	Attempts      int
	MaxAttempts   int
	NextAttemptAt time.Time
	LastError     *string
	CreatedAt     time.Time
	FinishedAt    *time.Time
	History       []Attempt
}

type Attempt struct {
	Number     int
	Status     string
	Error      *string
	StartedAt  time.Time
	FinishedAt time.Time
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

	attempts, err := queries.ListActionAttempts(ctx, executionID)
	if err != nil {
		return Execution{}, fmt.Errorf("list action attempts: %w", err)
	}
	history := make(map[uuid.UUID][]Attempt, len(runs))
	for _, a := range attempts {
		history[a.ActionRunID] = append(history[a.ActionRunID], Attempt{
			Number:     int(a.Attempt),
			Status:     a.Status,
			Error:      a.Error,
			StartedAt:  a.StartedAt,
			FinishedAt: a.FinishedAt,
		})
	}

	execution := toExecution(row)
	execution.ActionRuns = make([]ActionRun, 0, len(runs))
	for _, run := range runs {
		execution.ActionRuns = append(execution.ActionRuns, ActionRun{
			ID:            run.ID,
			Position:      int(run.Position),
			Type:          run.Type,
			Config:        run.Config,
			Status:        run.Status,
			Attempts:      int(run.Attempts),
			MaxAttempts:   int(run.MaxAttempts),
			NextAttemptAt: run.NextAttemptAt,
			LastError:     run.LastError,
			CreatedAt:     run.CreatedAt,
			FinishedAt:    run.FinishedAt,
			History:       history[run.ID],
		})
	}
	return execution, nil
}

func (s *Service) Retry(ctx context.Context, orgID, executionID uuid.UUID) (Execution, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Execution{}, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	queries := db.New(tx)

	status, err := queries.LockExecution(ctx, db.LockExecutionParams{OrganizationID: orgID, ID: executionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Execution{}, ErrNotFound
	}
	if err != nil {
		return Execution{}, fmt.Errorf("lock execution: %w", err)
	}
	if status != StatusFailed {
		return Execution{}, ErrNotRetryable
	}

	reset, err := queries.ResetFailedActionRuns(ctx, db.ResetFailedActionRunsParams{
		ExecutionID:   executionID,
		ExtraAttempts: DefaultMaxAttempts,
	})
	if err != nil {
		return Execution{}, fmt.Errorf("reset failed action runs: %w", err)
	}
	if reset == 0 {
		return Execution{}, ErrNotRetryable
	}

	if err := queries.ReopenExecution(ctx, executionID); err != nil {
		return Execution{}, fmt.Errorf("reopen execution: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Execution{}, fmt.Errorf("commit transaction: %w", err)
	}

	return s.Get(ctx, orgID, executionID)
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
