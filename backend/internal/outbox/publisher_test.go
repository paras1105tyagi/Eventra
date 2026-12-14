package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/events"
	"github.com/paras1105tyagi/eventra/backend/internal/testutil"
)

type fakePublisher struct {
	mu        sync.Mutex
	published []uuid.UUID
	failOn    int
	delay     time.Duration
}

func (f *fakePublisher) PublishEvent(ctx context.Context, eventID uuid.UUID) error {
	time.Sleep(f.delay)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failOn > 0 && len(f.published)+1 == f.failOn {
		f.failOn = 0
		return errors.New("rabbitmq unavailable")
	}
	f.published = append(f.published, eventID)
	return nil
}

func (f *fakePublisher) all() []uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.published)
}

func ingest(t *testing.T, pool *pgxpool.Pool, tenant testutil.Tenant, n int) []uuid.UUID {
	t.Helper()
	service := events.NewService(pool)
	ids := make([]uuid.UUID, 0, n)
	for range n {
		event, _, err := service.Ingest(context.Background(), events.IngestInput{
			OrganizationID: tenant.OrgID,
			APIKeyID:       tenant.KeyID,
			EventName:      "order.created",
			Payload:        json.RawMessage(`{}`),
		})
		if err != nil {
			t.Fatalf("Ingest() returned error: %v", err)
		}
		ids = append(ids, event.ID)
	}
	return ids
}

func unpublished(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox WHERE published_at IS NULL`).Scan(&n); err != nil {
		t.Fatalf("count unpublished: %v", err)
	}
	return n
}

func TestPublisher(t *testing.T) {
	pool := testutil.NewPostgres(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	tenant := testutil.NewTenant(t, pool, "Acme")

	t.Run("publishes unpublished events in order and marks them", func(t *testing.T) {
		ids := ingest(t, pool, tenant, 3)
		fake := &fakePublisher{}
		publisher := NewPublisher(pool, fake, logger)

		n, err := publisher.PublishBatch(ctx)
		if err != nil || n != 3 {
			t.Fatalf("PublishBatch() = %d, %v; want 3, nil", n, err)
		}
		if !slices.Equal(fake.all(), ids) {
			t.Errorf("published %v, want %v in order", fake.all(), ids)
		}
		if left := unpublished(t, pool); left != 0 {
			t.Errorf("unpublished rows = %d, want 0", left)
		}

		n, err = publisher.PublishBatch(ctx)
		if err != nil || n != 0 {
			t.Errorf("second PublishBatch() = %d, %v; want 0, nil", n, err)
		}
	})

	t.Run("a failed publish keeps the rest for the next batch", func(t *testing.T) {
		ids := ingest(t, pool, tenant, 3)
		fake := &fakePublisher{failOn: 2}
		publisher := NewPublisher(pool, fake, logger)

		n, err := publisher.PublishBatch(ctx)
		if err == nil || n != 1 {
			t.Fatalf("PublishBatch() = %d, %v; want 1 and an error", n, err)
		}
		if left := unpublished(t, pool); left != 2 {
			t.Errorf("unpublished rows = %d, want 2", left)
		}

		n, err = publisher.PublishBatch(ctx)
		if err != nil || n != 2 {
			t.Fatalf("retry PublishBatch() = %d, %v; want 2, nil", n, err)
		}
		if !slices.Equal(fake.all(), ids) {
			t.Errorf("published %v, want each event exactly once: %v", fake.all(), ids)
		}
	})

	t.Run("concurrent publishers never publish the same row twice", func(t *testing.T) {
		ids := ingest(t, pool, tenant, 20)
		fake := &fakePublisher{delay: 5 * time.Millisecond}

		var wg sync.WaitGroup
		for range 3 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				publisher := NewPublisher(pool, fake, logger)
				for {
					n, err := publisher.PublishBatch(ctx)
					if err != nil {
						t.Errorf("PublishBatch() returned error: %v", err)
						return
					}
					if n == 0 {
						return
					}
				}
			}()
		}
		wg.Wait()

		got := fake.all()
		slices.SortFunc(got, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
		if !slices.Equal(got, ids) {
			t.Errorf("published %d events, want each of the %d exactly once", len(got), len(ids))
		}
	})

	t.Run("Run publishes in the background and stops on cancel", func(t *testing.T) {
		ids := ingest(t, pool, tenant, 2)
		fake := &fakePublisher{}
		runCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			NewPublisher(pool, fake, logger).Run(runCtx)
			close(done)
		}()

		deadline := time.Now().Add(5 * time.Second)
		for len(fake.all()) < len(ids) && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		cancel()
		<-done

		if !slices.Equal(fake.all(), ids) {
			t.Errorf("published %v, want %v", fake.all(), ids)
		}
	})
}
