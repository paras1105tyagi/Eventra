package executions

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/actions"
	"github.com/paras1105tyagi/eventra/backend/internal/events"
	"github.com/paras1105tyagi/eventra/backend/internal/testutil"
	"github.com/paras1105tyagi/eventra/backend/internal/workflows"
)

type call struct {
	actionType string
	config     string
	delivery   actions.Delivery
}

type fakeExecutor struct {
	mu      sync.Mutex
	calls   []call
	failFor string
}

func (f *fakeExecutor) Execute(ctx context.Context, actionType string, config json.RawMessage, delivery actions.Delivery) error {
	f.mu.Lock()
	f.calls = append(f.calls, call{actionType, string(config), delivery})
	f.mu.Unlock()
	if f.failFor != "" && strings.Contains(string(config), f.failFor) {
		return errors.New("webhook returned status 503")
	}
	return nil
}

func (f *fakeExecutor) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type fixture struct {
	pool      *pgxpool.Pool
	events    *events.Service
	workflows *workflows.Service
}

func (fx fixture) workflow(t *testing.T, tenant testutil.Tenant, name, eventName string, urls ...string) workflows.Workflow {
	t.Helper()
	steps := make([]workflows.Action, 0, len(urls))
	for _, url := range urls {
		steps = append(steps, workflows.Action{Type: "webhook", Config: json.RawMessage(`{"url":"` + url + `"}`)})
	}
	wf, err := fx.workflows.Create(context.Background(), tenant.OrgID, tenant.UserID, workflows.Input{Name: name, EventName: eventName, Actions: steps})
	if err != nil {
		t.Fatalf("create workflow: %v", err)
	}
	return wf
}

func (fx fixture) event(t *testing.T, tenant testutil.Tenant, eventName string) uuid.UUID {
	t.Helper()
	event, _, err := fx.events.Ingest(context.Background(), events.IngestInput{
		OrganizationID: tenant.OrgID,
		APIKeyID:       tenant.KeyID,
		EventName:      eventName,
		Payload:        json.RawMessage(`{"order_id":1}`),
	})
	if err != nil {
		t.Fatalf("ingest event: %v", err)
	}
	return event.ID
}

type executionRow struct {
	workflowID uuid.UUID
	versionID  uuid.UUID
	status     string
}

func (fx fixture) executions(t *testing.T, eventID uuid.UUID) []executionRow {
	t.Helper()
	rows, err := fx.pool.Query(context.Background(),
		`SELECT workflow_id, workflow_version_id, status FROM executions WHERE event_id = $1 ORDER BY workflow_id`, eventID)
	if err != nil {
		t.Fatalf("query executions: %v", err)
	}
	defer rows.Close()
	var result []executionRow
	for rows.Next() {
		var r executionRow
		if err := rows.Scan(&r.workflowID, &r.versionID, &r.status); err != nil {
			t.Fatalf("scan execution: %v", err)
		}
		result = append(result, r)
	}
	return result
}

type runRow struct {
	status    string
	attempts  int
	lastError *string
}

func (fx fixture) runs(t *testing.T, eventID uuid.UUID) []runRow {
	t.Helper()
	rows, err := fx.pool.Query(context.Background(), `
		SELECT ar.status, ar.attempts, ar.last_error
		FROM action_runs ar JOIN executions e ON e.id = ar.execution_id
		WHERE e.event_id = $1 ORDER BY e.workflow_id, ar.position`, eventID)
	if err != nil {
		t.Fatalf("query action runs: %v", err)
	}
	defer rows.Close()
	var result []runRow
	for rows.Next() {
		var r runRow
		if err := rows.Scan(&r.status, &r.attempts, &r.lastError); err != nil {
			t.Fatalf("scan action run: %v", err)
		}
		result = append(result, r)
	}
	return result
}

func TestProcessor(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	fx := fixture{pool: pool, events: events.NewService(pool), workflows: workflows.NewService(pool, actions.DefaultRegistry())}

	t.Run("runs every action of every matching workflow", func(t *testing.T) {
		acme := testutil.NewTenant(t, pool, "Acme")
		globex := testutil.NewTenant(t, pool, "Globex")

		first := fx.workflow(t, acme, "First", "order.created", "https://a.com/1", "https://a.com/2")
		second := fx.workflow(t, acme, "Second", "order.created", "https://a.com/3")
		fx.workflow(t, acme, "Other event", "order.paid", "https://a.com/other")
		disabled := fx.workflow(t, acme, "Disabled", "order.created", "https://a.com/disabled")
		if _, err := fx.workflows.SetEnabled(ctx, acme.OrgID, disabled.ID, false); err != nil {
			t.Fatalf("disable: %v", err)
		}
		archived := fx.workflow(t, acme, "Archived", "order.created", "https://a.com/archived")
		if err := fx.workflows.Archive(ctx, acme.OrgID, archived.ID); err != nil {
			t.Fatalf("archive: %v", err)
		}
		fx.workflow(t, globex, "Other tenant", "order.created", "https://globex.com/hook")

		eventID := fx.event(t, acme, "order.created")
		executor := &fakeExecutor{}
		if err := NewProcessor(pool, executor, logger).ProcessEvent(ctx, eventID); err != nil {
			t.Fatalf("ProcessEvent() returned error: %v", err)
		}

		if executor.count() != 3 {
			t.Fatalf("executor called %d times, want 3", executor.count())
		}
		for _, c := range executor.calls {
			for _, forbidden := range []string{"other", "disabled", "archived", "globex"} {
				if strings.Contains(c.config, forbidden) {
					t.Errorf("ran an action that should not match: %s", c.config)
				}
			}
			if c.delivery.EventID != eventID || c.delivery.EventName != "order.created" || c.delivery.ID == uuid.Nil {
				t.Errorf("delivery = %+v, want the event and an action run id", c.delivery)
			}
		}

		execs := fx.executions(t, eventID)
		if len(execs) != 2 {
			t.Fatalf("executions = %d, want 2", len(execs))
		}
		versions := map[uuid.UUID]uuid.UUID{first.ID: first.ActiveVersion.ID, second.ID: second.ActiveVersion.ID}
		for _, e := range execs {
			if e.status != StatusSucceeded {
				t.Errorf("execution status = %q, want succeeded", e.status)
			}
			if versions[e.workflowID] != e.versionID {
				t.Errorf("execution recorded version %v, want the active version %v", e.versionID, versions[e.workflowID])
			}
		}
		for _, r := range fx.runs(t, eventID) {
			if r.status != StatusSucceeded || r.attempts != 1 || r.lastError != nil {
				t.Errorf("action run = %+v, want succeeded after 1 attempt", r)
			}
		}
	})

	t.Run("a failed action is recorded and fails its execution only", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Failing")
		fx.workflow(t, tenant, "Mixed", "order.created", "https://ok.com/hook", "https://down.com/hook")
		eventID := fx.event(t, tenant, "order.created")

		executor := &fakeExecutor{failFor: "down.com"}
		if err := NewProcessor(pool, executor, logger).ProcessEvent(ctx, eventID); err != nil {
			t.Fatalf("ProcessEvent() returned error: %v", err)
		}

		runs := fx.runs(t, eventID)
		if len(runs) != 2 || runs[0].status != StatusSucceeded || runs[1].status != StatusFailed {
			t.Fatalf("runs = %+v, want succeeded then failed", runs)
		}
		if runs[1].lastError == nil || !strings.Contains(*runs[1].lastError, "503") {
			t.Errorf("last_error = %v, want the failure reason", runs[1].lastError)
		}
		if execs := fx.executions(t, eventID); execs[0].status != StatusFailed {
			t.Errorf("execution status = %q, want failed", execs[0].status)
		}
	})

	t.Run("processing the same event again does not repeat work", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Redelivery")
		fx.workflow(t, tenant, "Once", "order.created", "https://a.com/1", "https://down.com/2")
		eventID := fx.event(t, tenant, "order.created")

		executor := &fakeExecutor{failFor: "down.com"}
		processor := NewProcessor(pool, executor, logger)
		for range 3 {
			if err := processor.ProcessEvent(ctx, eventID); err != nil {
				t.Fatalf("ProcessEvent() returned error: %v", err)
			}
		}

		if executor.count() != 2 {
			t.Errorf("executor called %d times over 3 deliveries, want 2 (once per action)", executor.count())
		}
		if execs := fx.executions(t, eventID); len(execs) != 1 {
			t.Errorf("executions = %d, want 1", len(execs))
		}
	})

	t.Run("after a crash only unfinished actions run again", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Crash")
		fx.workflow(t, tenant, "Crashy", "order.created", "https://a.com/done", "https://a.com/interrupted")
		eventID := fx.event(t, tenant, "order.created")

		executor := &fakeExecutor{}
		processor := NewProcessor(pool, executor, logger)
		if err := processor.ProcessEvent(ctx, eventID); err != nil {
			t.Fatalf("ProcessEvent() returned error: %v", err)
		}
		_, err := pool.Exec(ctx, `
			UPDATE action_runs SET status = 'pending', attempts = 0, finished_at = NULL
			WHERE config->>'url' = 'https://a.com/interrupted'`)
		if err != nil {
			t.Fatalf("simulate crash: %v", err)
		}
		_, err = pool.Exec(ctx, `UPDATE executions SET status = 'running', finished_at = NULL WHERE event_id = $1`, eventID)
		if err != nil {
			t.Fatalf("simulate crash: %v", err)
		}

		if err := processor.ProcessEvent(ctx, eventID); err != nil {
			t.Fatalf("ProcessEvent() after crash returned error: %v", err)
		}

		if executor.count() != 3 {
			t.Fatalf("executor called %d times, want 3 (2 + the interrupted one)", executor.count())
		}
		executor.mu.Lock()
		last := executor.calls[2].config
		executor.mu.Unlock()
		if !strings.Contains(last, "interrupted") {
			t.Errorf("re-ran %s, want only the interrupted action", last)
		}
		if execs := fx.executions(t, eventID); execs[0].status != StatusSucceeded {
			t.Errorf("execution status = %q, want succeeded", execs[0].status)
		}
	})

	t.Run("events without matching workflows and deleted events are fine", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Quiet")
		eventID := fx.event(t, tenant, "nothing.listens")

		executor := &fakeExecutor{}
		processor := NewProcessor(pool, executor, logger)
		if err := processor.ProcessEvent(ctx, eventID); err != nil {
			t.Fatalf("ProcessEvent() returned error: %v", err)
		}
		if err := processor.ProcessEvent(ctx, uuid.New()); err != nil {
			t.Fatalf("ProcessEvent(unknown) returned error: %v", err)
		}
		if executor.count() != 0 || len(fx.executions(t, eventID)) != 0 {
			t.Error("something ran for an event no workflow listens to")
		}
	})
}
