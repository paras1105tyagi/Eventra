package retention

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/actions"
	"github.com/paras1105tyagi/eventra/backend/internal/events"
	"github.com/paras1105tyagi/eventra/backend/internal/executions"
	"github.com/paras1105tyagi/eventra/backend/internal/testutil"
	"github.com/paras1105tyagi/eventra/backend/internal/workflows"
)

type okExecutor struct{}

func (okExecutor) Execute(ctx context.Context, actionType string, config json.RawMessage, delivery actions.Delivery) error {
	return nil
}

func count(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", sql, err)
	}
	return n
}

func TestCleaner(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tenant := testutil.NewTenant(t, pool, "Acme")

	_, err := workflows.NewService(pool, actions.DefaultRegistry()).Create(ctx, tenant.OrgID, tenant.UserID, workflows.Input{
		Name: "Notify", EventName: "order.created",
		Actions: []workflows.Action{{Type: "webhook", Config: json.RawMessage(`{"url":"https://a.com/hook"}`)}},
	})
	if err != nil {
		t.Fatalf("create workflow: %v", err)
	}

	ingest := events.NewService(pool)
	processor := executions.NewProcessor(pool, okExecutor{}, logger)
	send := func(age time.Duration) uuid.UUID {
		e, _, err := ingest.Ingest(ctx, events.IngestInput{OrganizationID: tenant.OrgID, APIKeyID: tenant.KeyID, EventName: "order.created", Payload: json.RawMessage(`{}`)})
		if err != nil {
			t.Fatalf("ingest: %v", err)
		}
		if err := processor.ProcessEvent(ctx, e.ID); err != nil {
			t.Fatalf("process: %v", err)
		}
		if _, err := pool.Exec(ctx, `UPDATE events SET received_at = now() - $2::interval WHERE id = $1`, e.ID, age.String()); err != nil {
			t.Fatalf("age event: %v", err)
		}
		return e.ID
	}

	var old []uuid.UUID
	for range 5 {
		old = append(old, send(8*24*time.Hour))
	}
	recent := send(6 * 24 * time.Hour)

	if _, err := pool.Exec(ctx, `
		INSERT INTO sessions (token_hash, user_id, expires_at) VALUES
		('expired', $1, now() - interval '1 minute'),
		('live', $1, now() + interval '1 day')`, tenant.UserID); err != nil {
		t.Fatalf("insert sessions: %v", err)
	}

	cleaner := NewCleaner(pool, logger, 7*24*time.Hour)
	cleaner.batchSize = 2
	result, err := cleaner.RunOnce(ctx)
	if err != nil {
		t.Fatalf("RunOnce() returned error: %v", err)
	}

	if result.Events != 5 || result.Sessions != 1 {
		t.Errorf("result = %+v, want 5 events and 1 session deleted", result)
	}

	t.Run("old events and everything they produced are gone", func(t *testing.T) {
		for table, sql := range map[string]string{
			"events":      `SELECT count(*) FROM events WHERE id = ANY($1)`,
			"outbox":      `SELECT count(*) FROM outbox WHERE event_id = ANY($1)`,
			"executions":  `SELECT count(*) FROM executions WHERE event_id = ANY($1)`,
			"action_runs": `SELECT count(*) FROM action_runs ar JOIN executions e ON e.id = ar.execution_id WHERE e.event_id = ANY($1)`,
		} {
			if n := count(t, pool, sql, old); n != 0 {
				t.Errorf("%s still has %d rows for old events", table, n)
			}
		}
		if n := count(t, pool, `SELECT count(*) FROM action_attempts`); n != 1 {
			t.Errorf("action_attempts has %d rows, want only the recent event's 1", n)
		}
	})

	t.Run("recent events and live sessions are kept", func(t *testing.T) {
		if n := count(t, pool, `SELECT count(*) FROM events WHERE id = $1`, recent); n != 1 {
			t.Error("the 6-day-old event was deleted")
		}
		if n := count(t, pool, `SELECT count(*) FROM executions WHERE event_id = $1 AND status = 'succeeded'`, recent); n != 1 {
			t.Error("the recent event's execution was deleted")
		}
		if n := count(t, pool, `SELECT count(*) FROM sessions WHERE token_hash = 'live'`); n != 1 {
			t.Error("a live session was deleted")
		}
	})

	t.Run("running again finds nothing to delete", func(t *testing.T) {
		result, err := cleaner.RunOnce(ctx)
		if err != nil || result != (Result{}) {
			t.Errorf("second RunOnce() = %+v, %v; want nothing deleted", result, err)
		}
	})
}
