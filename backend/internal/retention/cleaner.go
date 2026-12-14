package retention

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
)

const (
	defaultBatchSize = 1000
	defaultInterval  = time.Hour
)

type Cleaner struct {
	pool      *pgxpool.Pool
	logger    *slog.Logger
	maxAge    time.Duration
	batchSize int
	interval  time.Duration
}

func NewCleaner(pool *pgxpool.Pool, logger *slog.Logger, maxAge time.Duration) *Cleaner {
	return &Cleaner{pool: pool, logger: logger, maxAge: maxAge, batchSize: defaultBatchSize, interval: defaultInterval}
}

type Result struct {
	Events   int64
	Sessions int64
}

func (c *Cleaner) RunOnce(ctx context.Context) (Result, error) {
	queries := db.New(c.pool)
	cutoff := time.Now().Add(-c.maxAge)

	var result Result
	for {
		deleted, err := queries.DeleteOldEvents(ctx, db.DeleteOldEventsParams{Cutoff: cutoff, BatchSize: int32(c.batchSize)})
		if err != nil {
			return result, fmt.Errorf("delete old events: %w", err)
		}
		result.Events += deleted
		if deleted < int64(c.batchSize) {
			break
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
	}

	sessions, err := queries.DeleteExpiredSessions(ctx)
	if err != nil {
		return result, fmt.Errorf("delete expired sessions: %w", err)
	}
	result.Sessions = sessions
	return result, nil
}

func (c *Cleaner) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		result, err := c.RunOnce(ctx)
		deletedTotal.WithLabelValues("events").Add(float64(result.Events))
		deletedTotal.WithLabelValues("sessions").Add(float64(result.Sessions))
		switch {
		case err != nil && ctx.Err() == nil:
			c.logger.Error("retention cleanup failed", "error", err)
		case result.Events > 0 || result.Sessions > 0:
			c.logger.Info("retention cleanup finished", "events_deleted", result.Events, "sessions_deleted", result.Sessions, "max_age", c.maxAge)
		}
		timer.Reset(c.interval)
	}
}
