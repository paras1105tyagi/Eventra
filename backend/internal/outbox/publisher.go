package outbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
)

const (
	batchSize    = 100
	pollInterval = time.Second
)

type eventPublisher interface {
	PublishEvent(ctx context.Context, eventID uuid.UUID) error
}

type Publisher struct {
	pool      *pgxpool.Pool
	publisher eventPublisher
	logger    *slog.Logger
}

func NewPublisher(pool *pgxpool.Pool, publisher eventPublisher, logger *slog.Logger) *Publisher {
	return &Publisher{pool: pool, publisher: publisher, logger: logger}
}

func (p *Publisher) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		published, err := p.PublishBatch(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			p.logger.Error("outbox publish failed", "error", err, "published", published)
		}

		if published == batchSize && err == nil {
			timer.Reset(0)
		} else {
			timer.Reset(pollInterval)
		}
	}
}

func (p *Publisher) PublishBatch(ctx context.Context) (int, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	queries := db.New(tx)

	rows, err := queries.ClaimOutbox(ctx, batchSize)
	if err != nil {
		return 0, fmt.Errorf("claim outbox rows: %w", err)
	}
	if len(rows) == 0 {
		return 0, nil
	}

	published := make([]uuid.UUID, 0, len(rows))
	var publishErr error
	for _, row := range rows {
		if err := p.publisher.PublishEvent(ctx, row.EventID); err != nil {
			publishErr = fmt.Errorf("publish event %s: %w", row.EventID, err)
			break
		}
		published = append(published, row.ID)
	}

	if len(published) > 0 {
		if err := queries.MarkOutboxPublished(ctx, published); err != nil {
			return 0, fmt.Errorf("mark outbox published: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return 0, fmt.Errorf("commit transaction: %w", err)
		}
		publishedTotal.Add(float64(len(published)))
	}

	return len(published), publishErr
}
