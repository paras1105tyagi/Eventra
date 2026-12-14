package executions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/actions"
	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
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
	mu        sync.Mutex
	calls     []call
	failFor   string
	failTimes int
	permanent bool
	failures  int
}

func (f *fakeExecutor) Execute(ctx context.Context, actionType string, config json.RawMessage, delivery actions.Delivery) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{actionType, string(config), delivery})
	if f.failFor == "" || !strings.Contains(string(config), f.failFor) {
		return nil
	}
	if f.failTimes > 0 && f.failures >= f.failTimes {
		return nil
	}
	f.failures++
	if f.permanent {
		return actions.Permanent(errors.New("webhook returned status 404"))
	}
	return errors.New("webhook returned status 503")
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
	id        uuid.UUID
	status    string
	attempts  int
	lastError *string
	history   []string
}

func (fx fixture) runs(t *testing.T, eventID uuid.UUID) []runRow {
	t.Helper()
	rows, err := fx.pool.Query(context.Background(), `
		SELECT ar.id, ar.status, ar.attempts, ar.last_error,
		       ARRAY(SELECT at.status FROM action_attempts at WHERE at.action_run_id = ar.id ORDER BY at.attempt)
		FROM action_runs ar JOIN executions e ON e.id = ar.execution_id
		WHERE e.event_id = $1 ORDER BY e.workflow_id, ar.position`, eventID)
	if err != nil {
		t.Fatalf("query action runs: %v", err)
	}
	defer rows.Close()
	var result []runRow
	for rows.Next() {
		var r runRow
		if err := rows.Scan(&r.id, &r.status, &r.attempts, &r.lastError, &r.history); err != nil {
			t.Fatalf("scan action run: %v", err)
		}
		result = append(result, r)
	}
	return result
}

func noBackoff(int) time.Duration { return 0 }

func newTestProcessor(pool *pgxpool.Pool, executor actionExecutor, backoff func(int) time.Duration) *Processor {
	p := NewProcessor(pool, executor, slog.New(slog.NewTextHandler(io.Discard, nil)))
	p.backoff = backoff
	return p
}

func drain(t *testing.T, p *Processor) {
	t.Helper()
	for range 20 {
		n, err := p.RunDue(context.Background(), 100)
		if err != nil {
			t.Fatalf("RunDue() returned error: %v", err)
		}
		if n == 0 {
			return
		}
	}
	t.Fatal("RunDue() kept finding work")
}

func TestBackoff(t *testing.T) {
	tests := []struct {
		attempt int
		base    time.Duration
	}{
		{attempt: 1, base: 2 * time.Second},
		{attempt: 2, base: 4 * time.Second},
		{attempt: 3, base: 8 * time.Second},
		{attempt: 4, base: 16 * time.Second},
		{attempt: 9, base: 16 * time.Second},
	}
	for _, tc := range tests {
		for range 50 {
			got := Backoff(tc.attempt)
			low, high := tc.base*8/10, tc.base*12/10
			if got < low || got > high {
				t.Fatalf("Backoff(%d) = %v, want between %v and %v", tc.attempt, got, low, high)
			}
		}
	}
}

func TestProcessor(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx := context.Background()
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
		if err := newTestProcessor(pool, executor, Backoff).ProcessEvent(ctx, eventID); err != nil {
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
			if r.status != StatusSucceeded || r.attempts != 1 || r.lastError != nil || !slices.Equal(r.history, []string{"succeeded"}) {
				t.Errorf("action run = %+v, want succeeded after 1 recorded attempt", r)
			}
		}
	})

	t.Run("a temporary failure schedules a retry with backoff", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Backoff")
		fx.workflow(t, tenant, "Mixed", "order.created", "https://ok.com/hook", "https://down.com/hook")
		eventID := fx.event(t, tenant, "order.created")

		executor := &fakeExecutor{failFor: "down.com"}
		processor := newTestProcessor(pool, executor, Backoff)
		if err := processor.ProcessEvent(ctx, eventID); err != nil {
			t.Fatalf("ProcessEvent() returned error: %v", err)
		}

		runs := fx.runs(t, eventID)
		if runs[0].status != StatusSucceeded || runs[1].status != StatusPending || runs[1].attempts != 1 {
			t.Fatalf("runs = %+v, want succeeded and pending after 1 attempt", runs)
		}
		if runs[1].lastError == nil || !strings.Contains(*runs[1].lastError, "503") {
			t.Errorf("last_error = %v, want the failure reason", runs[1].lastError)
		}

		var wait time.Duration
		if err := pool.QueryRow(ctx, `SELECT next_attempt_at - now() FROM action_runs WHERE id = $1`, runs[1].id).Scan(&wait); err != nil {
			t.Fatalf("read next_attempt_at: %v", err)
		}
		if wait < time.Second || wait > 3*time.Second {
			t.Errorf("next attempt in %v, want about 2s", wait)
		}

		if n, err := processor.RunDue(ctx, 100); err != nil || n != 0 {
			t.Errorf("RunDue() = %d, %v; want nothing due before the backoff ends", n, err)
		}
		if execs := fx.executions(t, eventID); execs[0].status != StatusRunning {
			t.Errorf("execution status = %q, want running while a retry is pending", execs[0].status)
		}
	})

	t.Run("a retried action that recovers succeeds with full history", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Recovers")
		fx.workflow(t, tenant, "Flaky", "order.created", "https://flaky.com/hook")
		eventID := fx.event(t, tenant, "order.created")

		processor := newTestProcessor(pool, &fakeExecutor{failFor: "flaky.com", failTimes: 2}, noBackoff)
		if err := processor.ProcessEvent(ctx, eventID); err != nil {
			t.Fatalf("ProcessEvent() returned error: %v", err)
		}
		drain(t, processor)

		run := fx.runs(t, eventID)[0]
		if run.status != StatusSucceeded || run.attempts != 3 || !slices.Equal(run.history, []string{"failed", "failed", "succeeded"}) {
			t.Errorf("run = %+v, want succeeded on attempt 3 after two failures", run)
		}
		if execs := fx.executions(t, eventID); execs[0].status != StatusSucceeded {
			t.Errorf("execution status = %q, want succeeded", execs[0].status)
		}
	})

	t.Run("an action that keeps failing stops after the maximum attempts", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Exhausted")
		fx.workflow(t, tenant, "Down", "order.created", "https://down.com/hook")
		eventID := fx.event(t, tenant, "order.created")

		executor := &fakeExecutor{failFor: "down.com"}
		processor := newTestProcessor(pool, executor, noBackoff)
		if err := processor.ProcessEvent(ctx, eventID); err != nil {
			t.Fatalf("ProcessEvent() returned error: %v", err)
		}
		drain(t, processor)

		run := fx.runs(t, eventID)[0]
		if run.status != StatusFailed || run.attempts != DefaultMaxAttempts || len(run.history) != DefaultMaxAttempts {
			t.Errorf("run = %+v, want failed after %d attempts", run, DefaultMaxAttempts)
		}
		if executor.count() != DefaultMaxAttempts {
			t.Errorf("executor called %d times, want %d", executor.count(), DefaultMaxAttempts)
		}
		if execs := fx.executions(t, eventID); execs[0].status != StatusFailed {
			t.Errorf("execution status = %q, want failed", execs[0].status)
		}
	})

	t.Run("a permanent failure is not retried", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Permanent")
		fx.workflow(t, tenant, "Gone", "order.created", "https://gone.com/hook")
		eventID := fx.event(t, tenant, "order.created")

		executor := &fakeExecutor{failFor: "gone.com", permanent: true}
		processor := newTestProcessor(pool, executor, noBackoff)
		if err := processor.ProcessEvent(ctx, eventID); err != nil {
			t.Fatalf("ProcessEvent() returned error: %v", err)
		}
		drain(t, processor)

		run := fx.runs(t, eventID)[0]
		if run.status != StatusFailed || run.attempts != 1 || executor.count() != 1 {
			t.Errorf("run = %+v after %d calls, want failed after a single attempt", run, executor.count())
		}
	})

	t.Run("processing the same event again does not repeat work", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Redelivery")
		fx.workflow(t, tenant, "Once", "order.created", "https://a.com/1", "https://down.com/2")
		eventID := fx.event(t, tenant, "order.created")

		executor := &fakeExecutor{failFor: "down.com"}
		processor := newTestProcessor(pool, executor, Backoff)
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

	t.Run("an action whose worker died is recovered when its lease expires", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Crash")
		fx.workflow(t, tenant, "Crashy", "order.created", "https://a.com/done", "https://a.com/interrupted")
		eventID := fx.event(t, tenant, "order.created")

		executor := &fakeExecutor{}
		processor := newTestProcessor(pool, executor, noBackoff)
		if err := processor.ProcessEvent(ctx, eventID); err != nil {
			t.Fatalf("ProcessEvent() returned error: %v", err)
		}

		mustExec(t, pool, `DELETE FROM action_attempts WHERE action_run_id IN (SELECT id FROM action_runs WHERE config->>'url' = 'https://a.com/interrupted')`)
		mustExec(t, pool, `
			UPDATE action_runs SET status = 'running', locked_until = now() + interval '1 minute', finished_at = NULL
			WHERE config->>'url' = 'https://a.com/interrupted'`)
		mustExec(t, pool, `UPDATE executions SET status = 'running', finished_at = NULL WHERE event_id = $1`, eventID)

		if n, err := processor.RunDue(ctx, 100); err != nil || n != 0 {
			t.Fatalf("RunDue() = %d, %v; a live lease must not be taken over", n, err)
		}

		mustExec(t, pool, `UPDATE action_runs SET locked_until = now() - interval '1 second' WHERE config->>'url' = 'https://a.com/interrupted'`)
		drain(t, processor)

		if executor.count() != 3 {
			t.Fatalf("executor called %d times, want 3 (2 + the interrupted one)", executor.count())
		}
		executor.mu.Lock()
		last := executor.calls[2].config
		executor.mu.Unlock()
		if !strings.Contains(last, "interrupted") {
			t.Errorf("re-ran %s, want only the interrupted action", last)
		}
		for _, r := range fx.runs(t, eventID) {
			if r.status != StatusSucceeded || r.attempts != 1 || len(r.history) != 1 {
				t.Errorf("run = %+v, want succeeded with the interrupted attempt redone under the same number", r)
			}
		}
		if execs := fx.executions(t, eventID); execs[0].status != StatusSucceeded {
			t.Errorf("execution status = %q, want succeeded", execs[0].status)
		}
	})

	t.Run("a worker that lost its lease does not overwrite the new owner", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Fencing")
		fx.workflow(t, tenant, "Fenced", "order.created", "https://a.com/fenced")
		eventID := fx.event(t, tenant, "order.created")

		processor := newTestProcessor(pool, &fakeExecutor{}, noBackoff)
		if err := processor.prepare(ctx, mustEvent(t, pool, eventID)); err != nil {
			t.Fatalf("prepare: %v", err)
		}
		runs, err := processor.claim(ctx, &eventID, 10)
		if err != nil || len(runs) != 1 {
			t.Fatalf("claim = %d, %v; want 1 run", len(runs), err)
		}
		stale := runs[0]
		stale.Attempts--

		outcome, err := processor.record(ctx, stale, time.Now(), nil)
		if err != nil || outcome != outcomeLeaseLost {
			t.Fatalf("record() = %q, %v; want lease_lost", outcome, err)
		}
		run := fx.runs(t, eventID)[0]
		if run.status != StatusRunning || len(run.history) != 0 {
			t.Errorf("run = %+v, want untouched by the stale worker", run)
		}
	})

	t.Run("concurrent workers run each due action exactly once", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Concurrent")
		urls := make([]string, 10)
		for i := range urls {
			urls[i] = "https://a.com/" + string(rune('a'+i))
		}
		fx.workflow(t, tenant, "Wide", "order.created", urls...)
		var eventIDs []uuid.UUID
		for range 3 {
			eventIDs = append(eventIDs, fx.event(t, tenant, "order.created"))
		}

		executor := &fakeExecutor{}
		setup := newTestProcessor(pool, executor, noBackoff)
		for _, id := range eventIDs {
			if err := setup.prepare(ctx, mustEvent(t, pool, id)); err != nil {
				t.Fatalf("prepare: %v", err)
			}
		}

		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				p := newTestProcessor(pool, executor, noBackoff)
				for {
					n, err := p.RunDue(ctx, 5)
					if err != nil {
						t.Errorf("RunDue() returned error: %v", err)
						return
					}
					if n == 0 {
						return
					}
				}
			}()
		}
		wg.Wait()

		seen := map[uuid.UUID]int{}
		executor.mu.Lock()
		for _, c := range executor.calls {
			seen[c.delivery.ID]++
		}
		executor.mu.Unlock()
		if len(seen) != 30 {
			t.Errorf("ran %d distinct actions, want 30", len(seen))
		}
		for id, n := range seen {
			if n != 1 {
				t.Errorf("action %v ran %d times, want 1", id, n)
			}
		}
	})

	t.Run("the last result and the execution status are saved together", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Atomic")
		fx.workflow(t, tenant, "Single", "order.created", "https://a.com/only")
		eventID := fx.event(t, tenant, "order.created")

		processor := newTestProcessor(pool, &fakeExecutor{}, noBackoff)
		if err := processor.prepare(ctx, mustEvent(t, pool, eventID)); err != nil {
			t.Fatalf("prepare: %v", err)
		}
		runs, err := processor.claim(ctx, &eventID, 10)
		if err != nil || len(runs) != 1 {
			t.Fatalf("claim() = %d runs, %v; want 1 run", len(runs), err)
		}

		outcome, err := processor.record(ctx, runs[0], time.Now(), nil)
		if err != nil || outcome != outcomeSucceeded {
			t.Fatalf("record() = %q, %v; want succeeded", outcome, err)
		}
		if got := fx.executions(t, eventID); got[0].status != StatusSucceeded {
			t.Errorf("execution status = %q right after the last result was saved, want succeeded", got[0].status)
		}
	})

	t.Run("never leases more actions than it can run at once", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Wide event")
		for w := range 3 {
			urls := make([]string, 10)
			for i := range urls {
				urls[i] = fmt.Sprintf("https://a.com/%d/%d", w, i)
			}
			fx.workflow(t, tenant, fmt.Sprintf("Wide %d", w), "order.created", urls...)
		}
		eventID := fx.event(t, tenant, "order.created")

		probe := &leaseProbe{pool: pool, orgID: tenant.OrgID}
		if err := newTestProcessor(pool, probe, noBackoff).ProcessEvent(ctx, eventID); err != nil {
			t.Fatalf("ProcessEvent() returned error: %v", err)
		}
		if probe.calls != 30 {
			t.Errorf("ran %d actions, want 30", probe.calls)
		}
		if probe.maxLeased > maxParallelActions {
			t.Errorf("up to %d actions were leased at once, want at most %d", probe.maxLeased, maxParallelActions)
		}
	})

	t.Run("events without matching workflows and deleted events are fine", func(t *testing.T) {
		tenant := testutil.NewTenant(t, pool, "Quiet")
		eventID := fx.event(t, tenant, "nothing.listens")

		executor := &fakeExecutor{}
		processor := newTestProcessor(pool, executor, noBackoff)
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

type leaseProbe struct {
	pool      *pgxpool.Pool
	orgID     uuid.UUID
	mu        sync.Mutex
	calls     int
	maxLeased int
}

func (l *leaseProbe) Execute(ctx context.Context, actionType string, config json.RawMessage, delivery actions.Delivery) error {
	var leased int
	if err := l.pool.QueryRow(ctx, `
		SELECT count(*)
		FROM action_runs ar
		JOIN executions e ON e.id = ar.execution_id
		WHERE ar.status = 'running' AND e.organization_id = $1`, l.orgID).Scan(&leased); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	l.maxLeased = max(l.maxLeased, leased)
	return nil
}

func mustExec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}

func mustEvent(t *testing.T, pool *pgxpool.Pool, eventID uuid.UUID) db.GetEventForProcessingRow {
	t.Helper()
	event, err := db.New(pool).GetEventForProcessing(context.Background(), eventID)
	if err != nil {
		t.Fatalf("load event: %v", err)
	}
	return event
}
