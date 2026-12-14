package executions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/actions"
	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
)

const (
	StatusPending   = "pending"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"

	DefaultMaxAttempts = 5

	maxParallelActions = 10
	maxErrorLength     = 500
	actionTimeout      = 30 * time.Second
	leaseDuration      = 2 * time.Minute
	retryBaseDelay     = 2 * time.Second
	maxBackoffDoubling = 3
)

type actionExecutor interface {
	Execute(ctx context.Context, actionType string, config json.RawMessage, delivery actions.Delivery) error
}

type Processor struct {
	pool     *pgxpool.Pool
	executor actionExecutor
	logger   *slog.Logger
	backoff  func(attempt int) time.Duration
	lease    time.Duration
}

func NewProcessor(pool *pgxpool.Pool, executor actionExecutor, logger *slog.Logger) *Processor {
	return &Processor{pool: pool, executor: executor, logger: logger, backoff: Backoff, lease: leaseDuration}
}

func Backoff(attempt int) time.Duration {
	doublings := min(max(attempt-1, 0), maxBackoffDoubling)
	delay := retryBaseDelay << doublings
	jitter := 0.8 + 0.4*rand.Float64()
	return time.Duration(float64(delay) * jitter)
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

	for {
		runs, err := p.claim(ctx, &eventID, maxParallelActions)
		if err != nil {
			return err
		}
		if len(runs) == 0 {
			return nil
		}
		if err := p.runAll(ctx, runs); err != nil {
			return err
		}
	}
}

func (p *Processor) RunDue(ctx context.Context, limit int) (int, error) {
	runs, err := p.claim(ctx, nil, limit)
	if err != nil {
		return 0, err
	}
	return len(runs), p.runAll(ctx, runs)
}

func (p *Processor) claim(ctx context.Context, eventID *uuid.UUID, limit int) ([]db.ClaimActionRunsRow, error) {
	runs, err := db.New(p.pool).ClaimActionRuns(ctx, db.ClaimActionRunsParams{
		EventID:      eventID,
		RowLimit:     int32(limit),
		LeaseSeconds: p.lease.Seconds(),
	})
	if err != nil {
		return nil, fmt.Errorf("claim action runs: %w", err)
	}
	return runs, nil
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
				MaxAttempts: DefaultMaxAttempts,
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

func (p *Processor) runAll(ctx context.Context, runs []db.ClaimActionRunsRow) error {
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

			if err := p.runOne(ctx, run); err != nil {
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

func (p *Processor) runOne(ctx context.Context, run db.ClaimActionRunsRow) error {
	if run.PreviousStatus == StatusRunning {
		p.logger.Warn("recovered action whose worker stopped mid-attempt", "action_run_id", run.ID, "attempt", run.Attempts)
	}

	delivery := actions.Delivery{
		ID:         run.ID,
		EventID:    run.EventID,
		EventName:  run.EventName,
		Payload:    run.Payload,
		ReceivedAt: run.ReceivedAt,
	}

	started := time.Now()
	actionCtx, cancel := context.WithTimeout(ctx, actionTimeout)
	execErr := p.executor.Execute(actionCtx, run.Type, run.Config, delivery)
	cancel()

	if ctx.Err() != nil {
		return ctx.Err()
	}

	outcome, err := p.record(ctx, run, started, execErr)
	if err != nil {
		return err
	}
	attemptsTotal.WithLabelValues(run.Type, outcome).Inc()
	attemptDuration.WithLabelValues(run.Type).Observe(time.Since(started).Seconds())

	p.logger.Info("action attempt finished",
		"action_run_id", run.ID,
		"event_id", run.EventID,
		"type", run.Type,
		"attempt", run.Attempts,
		"outcome", outcome,
		"duration", time.Since(started),
	)

	return nil
}

const (
	outcomeSucceeded      = "succeeded"
	outcomeFailed         = "failed"
	outcomeRetryScheduled = "retry_scheduled"
	outcomeLeaseLost      = "lease_lost"
)

func (p *Processor) record(ctx context.Context, run db.ClaimActionRunsRow, started time.Time, execErr error) (string, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	queries := db.New(tx)

	if err := queries.LockExecutionForUpdate(ctx, run.ExecutionID); err != nil {
		return "", fmt.Errorf("lock execution: %w", err)
	}

	var errMsg *string
	if execErr != nil {
		msg := truncate(execErr.Error(), maxErrorLength)
		errMsg = &msg
	}

	outcome := outcomeSucceeded
	var updated int64
	switch {
	case execErr == nil:
		updated, err = queries.FinishActionRun(ctx, db.FinishActionRunParams{ID: run.ID, Attempt: run.Attempts, Status: StatusSucceeded})
	case actions.IsPermanent(execErr) || run.Attempts >= run.MaxAttempts:
		outcome = outcomeFailed
		updated, err = queries.FinishActionRun(ctx, db.FinishActionRunParams{ID: run.ID, Attempt: run.Attempts, Status: StatusFailed, LastError: errMsg})
	default:
		outcome = outcomeRetryScheduled
		updated, err = queries.ScheduleRetry(ctx, db.ScheduleRetryParams{
			ID:           run.ID,
			Attempt:      run.Attempts,
			LastError:    errMsg,
			DelaySeconds: p.backoff(int(run.Attempts)).Seconds(),
		})
	}
	if err != nil {
		return "", fmt.Errorf("update action run: %w", err)
	}
	if updated == 0 {
		return outcomeLeaseLost, nil
	}

	attemptStatus := StatusSucceeded
	if execErr != nil {
		attemptStatus = StatusFailed
	}
	err = queries.RecordAttempt(ctx, db.RecordAttemptParams{
		ActionRunID: run.ID,
		Attempt:     run.Attempts,
		Status:      attemptStatus,
		Error:       errMsg,
		StartedAt:   started,
	})
	if err != nil {
		return "", fmt.Errorf("record attempt: %w", err)
	}

	if outcome != outcomeRetryScheduled {
		if err := queries.FinishExecution(ctx, run.ExecutionID); err != nil {
			return "", fmt.Errorf("finish execution: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit transaction: %w", err)
	}
	return outcome, nil
}

func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
