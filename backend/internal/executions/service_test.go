package executions

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/paras1105tyagi/eventra/backend/internal/actions"
	"github.com/paras1105tyagi/eventra/backend/internal/events"
	"github.com/paras1105tyagi/eventra/backend/internal/testutil"
	"github.com/paras1105tyagi/eventra/backend/internal/workflows"
)

func TestServiceListAndGet(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	fx := fixture{pool: pool, events: events.NewService(pool), workflows: workflows.NewService(pool, actions.DefaultRegistry())}
	service := NewService(pool)

	acme := testutil.NewTenant(t, pool, "Acme")
	globex := testutil.NewTenant(t, pool, "Globex")
	wf := fx.workflow(t, acme, "Orders", "order.created", "https://ok.com/1", "https://down.com/2")
	fx.workflow(t, globex, "Globex orders", "order.created", "https://globex.com/1")

	processor := NewProcessor(pool, &fakeExecutor{failFor: "down.com", permanent: true}, logger)
	var acmeEvents []uuid.UUID
	for range 3 {
		id := fx.event(t, acme, "order.created")
		if err := processor.ProcessEvent(ctx, id); err != nil {
			t.Fatalf("ProcessEvent() returned error: %v", err)
		}
		acmeEvents = append(acmeEvents, id)
	}
	globexEvent := fx.event(t, globex, "order.created")
	if err := processor.ProcessEvent(ctx, globexEvent); err != nil {
		t.Fatalf("ProcessEvent() returned error: %v", err)
	}

	t.Run("lists the organization's executions newest first with workflow details", func(t *testing.T) {
		list, err := service.List(ctx, acme.OrgID, ListParams{Limit: 50})
		if err != nil {
			t.Fatalf("List() returned error: %v", err)
		}
		if len(list) != 3 {
			t.Fatalf("got %d executions, want 3", len(list))
		}
		for i, e := range list {
			if e.EventID != acmeEvents[len(acmeEvents)-1-i] {
				t.Errorf("executions[%d] is for event %v, want newest first", i, e.EventID)
			}
			if e.WorkflowName != "Orders" || e.WorkflowVersion != 1 || e.EventName != "order.created" || e.Status != StatusFailed {
				t.Errorf("execution = %+v, want Orders v1, order.created, failed", e)
			}
		}
	})

	t.Run("filters by status, event and cursor", func(t *testing.T) {
		succeeded, err := service.List(ctx, acme.OrgID, ListParams{Status: StatusSucceeded, Limit: 50})
		if err != nil || len(succeeded) != 0 {
			t.Errorf("succeeded = %d, %v; want 0", len(succeeded), err)
		}

		byEvent, err := service.List(ctx, acme.OrgID, ListParams{EventID: &acmeEvents[0], Limit: 50})
		if err != nil || len(byEvent) != 1 || byEvent[0].EventID != acmeEvents[0] {
			t.Errorf("by event = %+v, %v; want the one execution", byEvent, err)
		}

		first, err := service.List(ctx, acme.OrgID, ListParams{Limit: 2})
		if err != nil {
			t.Fatalf("List() returned error: %v", err)
		}
		rest, err := service.List(ctx, acme.OrgID, ListParams{Before: &first[1].ID, Limit: 2})
		if err != nil || len(rest) != 1 || rest[0].EventID != acmeEvents[0] {
			t.Errorf("second page = %+v, %v; want the oldest execution", rest, err)
		}
	})

	t.Run("get includes action runs in order", func(t *testing.T) {
		list, err := service.List(ctx, acme.OrgID, ListParams{Limit: 1})
		if err != nil {
			t.Fatalf("List() returned error: %v", err)
		}
		execution, err := service.Get(ctx, acme.OrgID, list[0].ID)
		if err != nil {
			t.Fatalf("Get() returned error: %v", err)
		}
		if execution.WorkflowID != wf.ID || len(execution.ActionRuns) != 2 {
			t.Fatalf("execution = %+v, want 2 action runs of the Orders workflow", execution)
		}
		runs := execution.ActionRuns
		if runs[0].Position != 0 || runs[0].Status != StatusSucceeded || runs[1].Status != StatusFailed || runs[1].LastError == nil {
			t.Errorf("runs = %+v, want succeeded then failed with an error", runs)
		}
	})

	t.Run("another organization's executions are invisible", func(t *testing.T) {
		globexList, err := service.List(ctx, globex.OrgID, ListParams{Limit: 50})
		if err != nil || len(globexList) != 1 {
			t.Fatalf("globex list = %d, %v; want 1", len(globexList), err)
		}
		if _, err := service.Get(ctx, acme.OrgID, globexList[0].ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get() of another org's execution error = %v, want ErrNotFound", err)
		}
		byEvent, err := service.List(ctx, acme.OrgID, ListParams{EventID: &globexEvent, Limit: 50})
		if err != nil || len(byEvent) != 0 {
			t.Errorf("filtering by another org's event = %d, %v; want 0", len(byEvent), err)
		}
	})

	t.Run("manual retry re-runs only failed actions with a fresh budget", func(t *testing.T) {
		list, err := service.List(ctx, acme.OrgID, ListParams{Limit: 1})
		if err != nil {
			t.Fatalf("List() returned error: %v", err)
		}
		id := list[0].ID

		retried, err := service.Retry(ctx, acme.OrgID, id)
		if err != nil {
			t.Fatalf("Retry() returned error: %v", err)
		}
		if retried.Status != StatusRunning || retried.FinishedAt != nil {
			t.Fatalf("execution = %+v, want running again", retried)
		}
		ok, down := retried.ActionRuns[0], retried.ActionRuns[1]
		if ok.Status != StatusSucceeded || down.Status != StatusPending || down.MaxAttempts != down.Attempts+DefaultMaxAttempts {
			t.Errorf("runs = %+v / %+v, want the succeeded one untouched and the failed one pending with a fresh budget", ok, down)
		}

		if _, err := service.Retry(ctx, acme.OrgID, id); !errors.Is(err, ErrNotRetryable) {
			t.Errorf("second Retry() error = %v, want ErrNotRetryable while it is running", err)
		}

		executor := &fakeExecutor{}
		if _, err := NewProcessor(pool, executor, logger).RunDue(ctx, 100); err != nil {
			t.Fatalf("RunDue() returned error: %v", err)
		}
		if executor.count() != 1 || !strings.Contains(executor.calls[0].config, "down.com") {
			t.Errorf("executor calls = %+v, want only the failed action", executor.calls)
		}

		done, err := service.Get(ctx, acme.OrgID, id)
		if err != nil {
			t.Fatalf("Get() returned error: %v", err)
		}
		history := done.ActionRuns[1].History
		if done.Status != StatusSucceeded || len(history) != 2 || history[0].Status != StatusFailed || history[1].Status != StatusSucceeded {
			t.Errorf("execution = %s with history %+v, want succeeded after a failed and a successful attempt", done.Status, history)
		}

		if _, err := service.Retry(ctx, acme.OrgID, id); !errors.Is(err, ErrNotRetryable) {
			t.Errorf("Retry() of a succeeded execution error = %v, want ErrNotRetryable", err)
		}
	})

	t.Run("another organization cannot retry", func(t *testing.T) {
		list, err := service.List(ctx, acme.OrgID, ListParams{Status: StatusFailed, Limit: 1})
		if err != nil || len(list) == 0 {
			t.Fatalf("List() = %d, %v; want a failed execution", len(list), err)
		}
		if _, err := service.Retry(ctx, globex.OrgID, list[0].ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("Retry() from another org error = %v, want ErrNotFound", err)
		}
	})

}
