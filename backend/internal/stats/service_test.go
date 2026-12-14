package stats

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/paras1105tyagi/eventra/backend/internal/actions"
	"github.com/paras1105tyagi/eventra/backend/internal/events"
	"github.com/paras1105tyagi/eventra/backend/internal/executions"
	"github.com/paras1105tyagi/eventra/backend/internal/testutil"
	"github.com/paras1105tyagi/eventra/backend/internal/workflows"
)

type fakeExecutor struct{}

func (fakeExecutor) Execute(ctx context.Context, actionType string, config json.RawMessage, delivery actions.Delivery) error {
	if strings.Contains(string(config), "down.com") {
		return actions.Permanent(errors.New("webhook returned status 404"))
	}
	return nil
}

func TestStats(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx := context.Background()
	eventService := events.NewService(pool)
	workflowService := workflows.NewService(pool, actions.DefaultRegistry())
	processor := executions.NewProcessor(pool, fakeExecutor{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	service := NewService(pool)

	acme := testutil.NewTenant(t, pool, "Acme")
	globex := testutil.NewTenant(t, pool, "Globex")
	testutil.NewTenant(t, pool, "Quiet")

	webhook := func(url string) workflows.Action {
		return workflows.Action{Type: "webhook", Config: json.RawMessage(`{"url":"` + url + `"}`)}
	}
	create := func(tenant testutil.Tenant, name, event string, steps ...workflows.Action) {
		if _, err := workflowService.Create(ctx, tenant.OrgID, tenant.UserID, workflows.Input{Name: name, EventName: event, Actions: steps}); err != nil {
			t.Fatalf("create workflow: %v", err)
		}
	}
	send := func(tenant testutil.Tenant, event string, n int) {
		for range n {
			e, _, err := eventService.Ingest(ctx, events.IngestInput{OrganizationID: tenant.OrgID, APIKeyID: tenant.KeyID, EventName: event, Payload: json.RawMessage(`{}`)})
			if err != nil {
				t.Fatalf("ingest: %v", err)
			}
			if err := processor.ProcessEvent(ctx, e.ID); err != nil {
				t.Fatalf("process: %v", err)
			}
		}
	}

	create(acme, "Orders", "order.created", webhook("https://ok.com/a"))
	create(acme, "Broken", "order.created", webhook("https://down.com/b"))
	create(globex, "Payments", "payment.failed", webhook("https://ok.com/c"))
	send(acme, "order.created", 3)
	send(acme, "nothing.listens", 2)
	send(globex, "payment.failed", 4)

	rng, _ := ParseRange("1h")

	t.Run("organization stats count only that organization", func(t *testing.T) {
		o, err := service.Organization(ctx, acme.OrgID, rng)
		if err != nil {
			t.Fatalf("Organization() returned error: %v", err)
		}
		want := Totals{Events: 5, Executions: 6, Succeeded: 3, Failed: 3}
		if o.Totals != want {
			t.Errorf("totals = %+v, want %+v", o.Totals, want)
		}
		if o.Actions.FirstTry != 3 || o.Actions.Failed != 3 {
			t.Errorf("actions = %+v, want 3 first-try successes and 3 failures", o.Actions)
		}

		var sum int64
		for _, p := range o.Series {
			sum += p.Succeeded + p.Failed + p.Running
		}
		if sum != 6 || len(o.Series) < 60 {
			t.Errorf("series sums to %d over %d buckets, want 6 over at least 60 one-minute buckets", sum, len(o.Series))
		}

		if len(o.Workflows) != 2 {
			t.Fatalf("workflows = %+v, want 2", o.Workflows)
		}
		for _, w := range o.Workflows {
			if w.Total != 3 {
				t.Errorf("workflow %s total = %d, want 3", w.Name, w.Total)
			}
		}

		if len(o.FailingActions) != 1 {
			t.Fatalf("failing actions = %+v, want 1", o.FailingActions)
		}
		f := o.FailingActions[0]
		if f.Target != "https://down.com/b" || f.Failures != 3 || !strings.Contains(f.LastError, "404") {
			t.Errorf("failing action = %+v, want down.com with 3 failures and its error", f)
		}
		if o.Organizations != nil {
			t.Error("organization stats must not include other organizations")
		}
	})

	t.Run("platform stats cover every organization", func(t *testing.T) {
		o, err := service.Platform(ctx, rng)
		if err != nil {
			t.Fatalf("Platform() returned error: %v", err)
		}
		if o.Totals.Executions != 10 || o.Totals.Events != 9 {
			t.Errorf("totals = %+v, want 10 executions and 9 events", o.Totals)
		}
		if o.Workflows != nil || o.FailingActions != nil {
			t.Error("platform stats must not expose workflow names or action targets")
		}

		byName := map[string]OrganizationStat{}
		for _, org := range o.Organizations {
			byName[org.Name] = org
		}
		if len(byName) != 3 {
			t.Fatalf("organizations = %+v, want 3", o.Organizations)
		}
		if a := byName["Acme"]; a.Executions != 6 || a.Failed != 3 || a.Events != 5 || a.Members != 1 || a.LastEventAt == nil {
			t.Errorf("acme = %+v", a)
		}
		if g := byName["Globex"]; g.Executions != 4 || g.Succeeded != 4 {
			t.Errorf("globex = %+v", g)
		}
		if q := byName["Quiet"]; q.Executions != 0 || q.LastEventAt != nil {
			t.Errorf("quiet = %+v, want no activity and no last event", q)
		}
	})

	t.Run("an organization with no activity has empty but valid stats", func(t *testing.T) {
		quiet := testutil.NewTenant(t, pool, "Empty")
		o, err := service.Organization(ctx, quiet.OrgID, rng)
		if err != nil {
			t.Fatalf("Organization() returned error: %v", err)
		}
		if o.Totals != (Totals{}) || len(o.Workflows) != 0 || len(o.FailingActions) != 0 {
			t.Errorf("overview = %+v, want zeros", o)
		}
		if _, err := service.Organization(ctx, uuid.New(), rng); err != nil {
			t.Errorf("unknown organization returned error: %v", err)
		}
	})
}

func TestParseRange(t *testing.T) {
	for _, name := range []string{"", "1h", "24h", "7d"} {
		if _, ok := ParseRange(name); !ok {
			t.Errorf("ParseRange(%q) rejected a valid range", name)
		}
	}
	for _, name := range []string{"2h", "30d", "1H", "all"} {
		if _, ok := ParseRange(name); ok {
			t.Errorf("ParseRange(%q) accepted an invalid range", name)
		}
	}
	if r, _ := ParseRange(""); r.Name != DefaultRange {
		t.Errorf("empty range = %q, want %q", r.Name, DefaultRange)
	}
}
