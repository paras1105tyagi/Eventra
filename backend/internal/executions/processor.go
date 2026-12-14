package executions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/actions"
	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
)

const (
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"

	maxParallelActions = 10
	maxErrorLength     = 500
)

type actionExecutor interface {
	Execute(ctx context.Context, actionType string, config json.RawMessage, delivery actions.Delivery) error
}

type Processor struct {
	pool     *pgxpool.Pool
	executor actionExecutor
	logger   *slog.Logger
}

func NewProcessor(pool *pgxpool.Pool, executor actionExecutor, logger *slog.Logger) *Processor {
	return &Processor{pool: pool, executor: executor, logger: logger}
}

type storedAction struct {
	Type   string          `json:"type"`
	Config json.RawMessage `json:"config"`
}

func (p *Processor) ProcessEvent(ctx context.Context, eventID uuid.UUID) error {
	event, err := db.New(p.pool).GetEventForProcessing(ctx, eventID)
	if errors.Is(err, pgx.ErrNoRows) {
		p.logger.Warn("event no longer exists, skipping", "event_id", eventID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("get event: %w", err)
	}

	if err := p.prepare(ctx, event); err != nil {
		return err
	}

	runs, err := db.New(p.pool).ListPendingActionRuns(ctx, eventID)
	if err != nil {
		return fmt.Errorf("list pending action runs: %w", err)
	}

	delivery := actions.Delivery{
		EventID:    event.ID,
		EventName:  event.EventName,
		Payload:    event.Payload,
		ReceivedAt: event.ReceivedAt,
	}
	if err := p.runAll(ctx, runs, delivery); err != nil {
		return err
	}

	if err := db.New(p.pool).FinishExecutions(ctx, eventID); err != nil {
		return fmt.Errorf("finish executions: %w", err)
	}
	return nil
}

func (p *Processor) prepare(ctx context.Context, event db.GetEventForProcessingRow) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	queries := db.New(tx)

	matches, err := queries.MatchWorkflows(ctx, db.MatchWorkflowsParams{
		OrganizationID: event.OrganizationID,
		EventName:      event.EventName,
	})
	if err != nil {
		return fmt.Errorf("match workflows: %w", err)
	}

	for _, match := range matches {
		executionID, err := queries.CreateExecution(ctx, db.CreateExecutionParams{
			OrganizationID:    event.OrganizationID,
			EventID:           event.ID,
			WorkflowID:        match.WorkflowID,
			WorkflowVersionID: match.VersionID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("create execution: %w", err)
		}

		var steps []storedAction
		if err := json.Unmarshal(match.Actions, &steps); err != nil {
			return fmt.Errorf("decode workflow actions: %w", err)
		}
		for i, step := range steps {
			err := queries.CreateActionRun(ctx, db.CreateActionRunParams{
				ExecutionID: executionID,
				Position:    int32(i),
				Type:        step.Type,
				Config:      step.Config,
			})
			if err != nil {
				return fmt.Errorf("create action run: %w", err)
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

func (p *Processor) runAll(ctx context.Context, runs []db.ListPendingActionRunsRow, delivery actions.Delivery) error {
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		slots    = make(chan struct{}, maxParallelActions)
	)

	for _, run := range runs {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()

			if err := p.runOne(ctx, run, delivery); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return firstErr
}

func (p *Processor) runOne(ctx context.Context, run db.ListPendingActionRunsRow, delivery actions.Delivery) error {
	delivery.ID = run.ID

	start := time.Now()
	execErr := p.executor.Execute(ctx, run.Type, run.Config, delivery)

	if ctx.Err() != nil {
		return ctx.Err()
	}

	status := StatusSucceeded
	var lastError *string
	if execErr != nil {
		status = StatusFailed
		msg := truncate(execErr.Error(), maxErrorLength)
		lastError = &msg
	}

	p.logger.Info("action finished",
		"action_run_id", run.ID,
		"event_id", delivery.EventID,
		"type", run.Type,
		"status", status,
		"duration", time.Since(start),
	)

	err := db.New(p.pool).CompleteActionRun(ctx, db.CompleteActionRunParams{
		ID:        run.ID,
		Status:    status,
		LastError: lastError,
	})
	if err != nil {
		return fmt.Errorf("complete action run: %w", err)
	}
	return nil
}

func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
