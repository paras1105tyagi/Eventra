package workflows

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/actions"
	"github.com/paras1105tyagi/eventra/backend/internal/testutil"
)

func createOrgAndUser(t *testing.T, pool *pgxpool.Pool, name string) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	var orgID, userID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ($1) RETURNING id`, name).Scan(&orgID); err != nil {
		t.Fatalf("create organization: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ($1, 'x') RETURNING id`, strings.ToLower(name)+"@example.com").Scan(&userID); err != nil {
		t.Fatalf("create user: %v", err)
	}
	return orgID, userID
}

func compact(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		t.Fatalf("compact %s: %v", raw, err)
	}
	return buf.String()
}

func webhook(url string) Action {
	return Action{Type: "webhook", Config: json.RawMessage(`{"url":"` + url + `"}`)}
}

func validInput(name string) Input {
	return Input{Name: name, EventName: "order.created", Actions: []Action{webhook("https://shop.com/hooks")}}
}

func TestServiceWorkflows(t *testing.T) {
	pool := testutil.NewPostgres(t)
	service := NewService(pool, actions.DefaultRegistry())
	ctx := context.Background()
	acme, alice := createOrgAndUser(t, pool, "Acme")
	globex, _ := createOrgAndUser(t, pool, "Globex")

	t.Run("create stores version 1 as the active version", func(t *testing.T) {
		workflow, err := service.Create(ctx, acme, alice, Input{
			Name:      "  New orders  ",
			EventName: "order.created",
			Actions: []Action{
				webhook(" https://shop.com/hooks "),
				{Type: "email", Config: json.RawMessage(`{"to":"ops@shop.com","subject":"New order"}`)},
			},
		})
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}
		if workflow.Name != "New orders" || !workflow.Enabled {
			t.Errorf("workflow = %+v, want trimmed name and enabled", workflow)
		}
		v := workflow.ActiveVersion
		if v.Number != 1 || v.EventName != "order.created" || len(v.Actions) != 2 {
			t.Errorf("active version = %+v, want version 1 with 2 actions", v)
		}
		if compact(t, v.Actions[0].Config) != `{"url":"https://shop.com/hooks"}` {
			t.Errorf("webhook config = %s, want the normalized config", v.Actions[0].Config)
		}
		if v.CreatedBy == nil || *v.CreatedBy != alice {
			t.Errorf("created_by = %v, want %v", v.CreatedBy, alice)
		}
	})

	t.Run("update creates a new version and keeps the old one unchanged", func(t *testing.T) {
		original, err := service.Create(ctx, acme, alice, validInput("Versioned"))
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}

		updated, err := service.Update(ctx, acme, alice, original.ID, Input{
			Name:      "Versioned v2",
			EventName: "order.paid",
			Actions:   []Action{webhook("https://shop.com/v2")},
		})
		if err != nil {
			t.Fatalf("Update() returned error: %v", err)
		}
		if updated.ActiveVersion.Number != 2 || updated.ActiveVersion.EventName != "order.paid" || updated.Name != "Versioned v2" {
			t.Errorf("updated = %+v, want version 2 for order.paid", updated)
		}

		versions, err := service.ListVersions(ctx, acme, original.ID)
		if err != nil {
			t.Fatalf("ListVersions() returned error: %v", err)
		}
		if len(versions) != 2 || versions[0].Number != 2 || versions[1].Number != 1 {
			t.Fatalf("versions = %+v, want [2, 1]", versions)
		}
		if versions[1].EventName != "order.created" || compact(t, versions[1].Actions[0].Config) != `{"url":"https://shop.com/hooks"}` {
			t.Errorf("version 1 = %+v, want it unchanged", versions[1])
		}
	})

	t.Run("activate rolls back, and the next edit continues the numbering", func(t *testing.T) {
		workflow, err := service.Create(ctx, acme, alice, validInput("Rollback"))
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}
		if _, err := service.Update(ctx, acme, alice, workflow.ID, Input{Name: "Rollback", EventName: "order.paid", Actions: []Action{webhook("https://shop.com/v2")}}); err != nil {
			t.Fatalf("Update() returned error: %v", err)
		}

		rolledBack, err := service.Activate(ctx, acme, workflow.ID, 1)
		if err != nil {
			t.Fatalf("Activate() returned error: %v", err)
		}
		if rolledBack.ActiveVersion.Number != 1 || rolledBack.ActiveVersion.EventName != "order.created" {
			t.Errorf("active version = %+v, want version 1", rolledBack.ActiveVersion)
		}

		next, err := service.Update(ctx, acme, alice, workflow.ID, validInput("Rollback"))
		if err != nil {
			t.Fatalf("Update() returned error: %v", err)
		}
		if next.ActiveVersion.Number != 3 {
			t.Errorf("version after rollback and edit = %d, want 3", next.ActiveVersion.Number)
		}

		if _, err := service.Activate(ctx, acme, workflow.ID, 99); !errors.Is(err, ErrVersionNotFound) {
			t.Errorf("Activate(99) error = %v, want ErrVersionNotFound", err)
		}
	})

	t.Run("concurrent edits get unique, consecutive version numbers", func(t *testing.T) {
		workflow, err := service.Create(ctx, acme, alice, validInput("Concurrent"))
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}

		const edits = 8
		var wg sync.WaitGroup
		errs := make(chan error, edits)
		for range edits {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := service.Update(ctx, acme, alice, workflow.ID, validInput("Concurrent")); err != nil {
					errs <- err
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Errorf("concurrent Update() returned error: %v", err)
		}

		versions, err := service.ListVersions(ctx, acme, workflow.ID)
		if err != nil {
			t.Fatalf("ListVersions() returned error: %v", err)
		}
		if len(versions) != edits+1 {
			t.Fatalf("versions = %d, want %d", len(versions), edits+1)
		}
		for i, v := range versions {
			if want := edits + 1 - i; v.Number != want {
				t.Errorf("versions[%d] = %d, want %d", i, v.Number, want)
			}
		}
	})

	t.Run("enable, disable and archive", func(t *testing.T) {
		workflow, err := service.Create(ctx, acme, alice, validInput("Toggle"))
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}

		disabled, err := service.SetEnabled(ctx, acme, workflow.ID, false)
		if err != nil || disabled.Enabled {
			t.Fatalf("SetEnabled(false) = %+v, %v", disabled, err)
		}
		enabled, err := service.SetEnabled(ctx, acme, workflow.ID, true)
		if err != nil || !enabled.Enabled {
			t.Fatalf("SetEnabled(true) = %+v, %v", enabled, err)
		}

		if err := service.Archive(ctx, acme, workflow.ID); err != nil {
			t.Fatalf("Archive() returned error: %v", err)
		}
		if _, err := service.Get(ctx, acme, workflow.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get() after archive error = %v, want ErrNotFound", err)
		}
		if _, err := service.Update(ctx, acme, alice, workflow.ID, validInput("Toggle")); !errors.Is(err, ErrNotFound) {
			t.Errorf("Update() after archive error = %v, want ErrNotFound", err)
		}
		if _, err := service.SetEnabled(ctx, acme, workflow.ID, true); !errors.Is(err, ErrNotFound) {
			t.Errorf("SetEnabled() after archive error = %v, want ErrNotFound", err)
		}
		if err := service.Archive(ctx, acme, workflow.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("second Archive() error = %v, want ErrNotFound", err)
		}

		list, err := service.List(ctx, acme)
		if err != nil {
			t.Fatalf("List() returned error: %v", err)
		}
		for _, w := range list {
			if w.ID == workflow.ID {
				t.Error("archived workflow is still listed")
			}
		}

		var versionRows int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM workflow_versions WHERE workflow_id = $1`, workflow.ID).Scan(&versionRows); err != nil {
			t.Fatalf("count versions: %v", err)
		}
		if versionRows != 1 {
			t.Errorf("version rows after archive = %d, want 1 (history kept)", versionRows)
		}
	})

	t.Run("another organization cannot see or change a workflow", func(t *testing.T) {
		workflow, err := service.Create(ctx, acme, alice, validInput("Private"))
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}

		if _, err := service.Get(ctx, globex, workflow.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get() error = %v, want ErrNotFound", err)
		}
		if _, err := service.ListVersions(ctx, globex, workflow.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("ListVersions() error = %v, want ErrNotFound", err)
		}
		if _, err := service.Update(ctx, globex, alice, workflow.ID, validInput("Hijack")); !errors.Is(err, ErrNotFound) {
			t.Errorf("Update() error = %v, want ErrNotFound", err)
		}
		if _, err := service.Activate(ctx, globex, workflow.ID, 1); !errors.Is(err, ErrNotFound) {
			t.Errorf("Activate() error = %v, want ErrNotFound", err)
		}
		if _, err := service.SetEnabled(ctx, globex, workflow.ID, false); !errors.Is(err, ErrNotFound) {
			t.Errorf("SetEnabled() error = %v, want ErrNotFound", err)
		}
		if err := service.Archive(ctx, globex, workflow.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("Archive() error = %v, want ErrNotFound", err)
		}

		globexList, err := service.List(ctx, globex)
		if err != nil {
			t.Fatalf("List() returned error: %v", err)
		}
		if len(globexList) != 0 {
			t.Errorf("globex sees %d workflows, want 0", len(globexList))
		}

		still, err := service.Get(ctx, acme, workflow.ID)
		if err != nil || still.Name != "Private" || !still.Enabled {
			t.Errorf("acme's workflow changed: %+v, %v", still, err)
		}
	})

	t.Run("an active version must belong to its own workflow", func(t *testing.T) {
		first, err := service.Create(ctx, acme, alice, validInput("First"))
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}
		second, err := service.Create(ctx, acme, alice, validInput("Second"))
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}
		_, err = pool.Exec(ctx, `UPDATE workflows SET active_version_id = $1 WHERE id = $2`, second.ActiveVersion.ID, first.ID)
		if err == nil {
			t.Error("database allowed a workflow to point at another workflow's version")
		}
	})

	t.Run("rejects invalid input", func(t *testing.T) {
		tooMany := make([]Action, 11)
		for i := range tooMany {
			tooMany[i] = webhook("https://a.com")
		}

		tests := []struct {
			name  string
			input Input
			field string
		}{
			{name: "blank name", input: Input{Name: " ", EventName: "a", Actions: []Action{webhook("https://a.com")}}, field: "name"},
			{name: "long name", input: Input{Name: strings.Repeat("n", 101), EventName: "a", Actions: []Action{webhook("https://a.com")}}, field: "name"},
			{name: "name with control character", input: Input{Name: "a\x00b", EventName: "a", Actions: []Action{webhook("https://a.com")}}, field: "name"},
			{name: "bad event name", input: Input{Name: "n", EventName: "Order Created", Actions: []Action{webhook("https://a.com")}}, field: "event_name"},
			{name: "no actions", input: Input{Name: "n", EventName: "a"}, field: "actions"},
			{name: "too many actions", input: Input{Name: "n", EventName: "a", Actions: tooMany}, field: "actions"},
			{name: "unknown action type", input: Input{Name: "n", EventName: "a", Actions: []Action{webhook("https://a.com"), {Type: "slack", Config: json.RawMessage(`{}`)}}}, field: "actions[1]"},
			{name: "invalid action config", input: Input{Name: "n", EventName: "a", Actions: []Action{webhook("not-a-url")}}, field: "actions[0]"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, err := service.Create(ctx, acme, alice, tc.input)
				var validationErr *ValidationError
				if !errors.As(err, &validationErr) {
					t.Fatalf("error = %v, want ValidationError", err)
				}
				if validationErr.Field != tc.field {
					t.Errorf("field = %q, want %q", validationErr.Field, tc.field)
				}
			})
		}
	})

	t.Run("deleting an organization removes its workflows", func(t *testing.T) {
		org, user := createOrgAndUser(t, pool, "Doomed")
		if _, err := service.Create(ctx, org, user, validInput("Gone")); err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM organizations WHERE id = $1`, org); err != nil {
			t.Fatalf("delete organization: %v", err)
		}
	})
}
