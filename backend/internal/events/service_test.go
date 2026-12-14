package events

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/testutil"
)

type tenant struct {
	orgID uuid.UUID
	keyID uuid.UUID
}

func createTenant(t *testing.T, pool *pgxpool.Pool, name string) tenant {
	t.Helper()
	ctx := context.Background()
	var tn tenant
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ($1) RETURNING id`, name).Scan(&tn.orgID); err != nil {
		t.Fatalf("create organization: %v", err)
	}
	err := pool.QueryRow(ctx,
		`INSERT INTO api_keys (organization_id, name, prefix, key_hash) VALUES ($1, 'test', 'eventra_test', $2) RETURNING id`,
		tn.orgID, []byte(uuid.NewString()),
	).Scan(&tn.keyID)
	if err != nil {
		t.Fatalf("create api key: %v", err)
	}
	return tn
}

func countRows(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return n
}

func input(tn tenant, name, payload, key string) IngestInput {
	return IngestInput{
		OrganizationID: tn.orgID,
		APIKeyID:       tn.keyID,
		EventName:      name,
		Payload:        json.RawMessage(payload),
		IdempotencyKey: key,
	}
}

func TestServiceIngest(t *testing.T) {
	pool := testutil.NewPostgres(t)
	service := NewService(pool)
	ctx := context.Background()
	acme := createTenant(t, pool, "Acme")
	globex := createTenant(t, pool, "Globex")

	t.Run("stores the event and an outbox row in one transaction", func(t *testing.T) {
		event, created, err := service.Ingest(ctx, input(acme, "order.created", `{"order_id": 1}`, ""))
		if err != nil {
			t.Fatalf("Ingest() returned error: %v", err)
		}
		if !created {
			t.Error("created = false, want true")
		}
		if n := countRows(t, pool, `SELECT count(*) FROM outbox WHERE event_id = $1 AND published_at IS NULL`, event.ID); n != 1 {
			t.Errorf("outbox rows = %d, want 1", n)
		}

		stored, err := service.Get(ctx, acme.orgID, event.ID)
		if err != nil {
			t.Fatalf("Get() returned error: %v", err)
		}
		if !strings.Contains(string(stored.Payload), `"order_id": 1`) {
			t.Errorf("payload = %s, want it to contain order_id 1", stored.Payload)
		}
	})

	t.Run("without an idempotency key every request is a new event", func(t *testing.T) {
		first, _, err := service.Ingest(ctx, input(acme, "page.viewed", `{}`, ""))
		if err != nil {
			t.Fatalf("Ingest() returned error: %v", err)
		}
		second, _, err := service.Ingest(ctx, input(acme, "page.viewed", `{}`, ""))
		if err != nil {
			t.Fatalf("Ingest() returned error: %v", err)
		}
		if first.ID == second.ID {
			t.Error("two requests without a key returned the same event")
		}
	})

	t.Run("a retry with the same key returns the original event", func(t *testing.T) {
		first, created, err := service.Ingest(ctx, input(acme, "order.paid", `{"order_id": 2}`, "order-2-paid"))
		if err != nil || !created {
			t.Fatalf("first Ingest() = created %v, error %v", created, err)
		}
		retry, created, err := service.Ingest(ctx, input(acme, "order.paid", `{ "order_id" : 2 }`, "order-2-paid"))
		if err != nil {
			t.Fatalf("retry Ingest() returned error: %v", err)
		}
		if created {
			t.Error("retry created = true, want false")
		}
		if retry.ID != first.ID {
			t.Errorf("retry id = %v, want original %v", retry.ID, first.ID)
		}
		if n := countRows(t, pool, `SELECT count(*) FROM outbox WHERE event_id = $1`, first.ID); n != 1 {
			t.Errorf("outbox rows = %d, want 1", n)
		}
	})

	t.Run("the same key with a different request is a conflict", func(t *testing.T) {
		if _, _, err := service.Ingest(ctx, input(acme, "order.shipped", `{"order_id": 3}`, "order-3")); err != nil {
			t.Fatalf("first Ingest() returned error: %v", err)
		}
		_, _, err := service.Ingest(ctx, input(acme, "order.shipped", `{"order_id": 999}`, "order-3"))
		if !errors.Is(err, ErrIdempotencyConflict) {
			t.Errorf("error = %v, want ErrIdempotencyConflict", err)
		}
	})

	t.Run("idempotency keys are scoped to the organization", func(t *testing.T) {
		a, _, err := service.Ingest(ctx, input(acme, "user.signed_up", `{}`, "shared-key"))
		if err != nil {
			t.Fatalf("Ingest() for acme returned error: %v", err)
		}
		g, created, err := service.Ingest(ctx, input(globex, "user.signed_up", `{}`, "shared-key"))
		if err != nil {
			t.Fatalf("Ingest() for globex returned error: %v", err)
		}
		if !created || g.ID == a.ID {
			t.Error("globex's event was treated as a retry of acme's")
		}
	})

	t.Run("concurrent retries create exactly one event", func(t *testing.T) {
		const attempts = 10
		var wg sync.WaitGroup
		results := make(chan bool, attempts)
		errs := make(chan error, attempts)

		for range attempts {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, created, err := service.Ingest(ctx, input(acme, "invoice.created", `{"invoice": 7}`, "invoice-7"))
				if err != nil {
					errs <- err
					return
				}
				results <- created
			}()
		}
		wg.Wait()
		close(results)
		close(errs)

		for err := range errs {
			t.Errorf("concurrent Ingest() returned error: %v", err)
		}
		createdCount := 0
		for created := range results {
			if created {
				createdCount++
			}
		}
		if createdCount != 1 {
			t.Errorf("created = %d times, want exactly 1", createdCount)
		}
		if n := countRows(t, pool, `SELECT count(*) FROM events WHERE organization_id = $1 AND idempotency_key = 'invoice-7'`, acme.orgID); n != 1 {
			t.Errorf("stored events = %d, want 1", n)
		}
	})

	t.Run("rejects invalid input", func(t *testing.T) {
		tests := []struct {
			name      string
			eventName string
			payload   string
			key       string
			field     string
		}{
			{name: "empty event name", eventName: "", payload: `{}`, field: "event_name"},
			{name: "uppercase event name", eventName: "Order.Created", payload: `{}`, field: "event_name"},
			{name: "event name with spaces", eventName: "order created", payload: `{}`, field: "event_name"},
			{name: "event name too long", eventName: strings.Repeat("a", 101), payload: `{}`, field: "event_name"},
			{name: "missing payload", eventName: "a", payload: ``, field: "payload"},
			{name: "null payload", eventName: "a", payload: `null`, field: "payload"},
			{name: "array payload", eventName: "a", payload: `[1,2]`, field: "payload"},
			{name: "string payload", eventName: "a", payload: `"hi"`, field: "payload"},
			{name: "idempotency key too long", eventName: "a", payload: `{}`, key: strings.Repeat("k", 256), field: "Idempotency-Key"},
			{name: "idempotency key with space", eventName: "a", payload: `{}`, key: "order 1", field: "Idempotency-Key"},
			{name: "idempotency key not ASCII", eventName: "a", payload: `{}`, key: "k\xff\xfe", field: "Idempotency-Key"},
			{name: "payload with NUL escape", eventName: "a", payload: `{"x":"a\u0000b"}`, field: "payload"},
			{name: "payload with unpaired surrogate", eventName: "a", payload: `{"x":"\ud800"}`, field: "payload"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, _, err := service.Ingest(ctx, input(acme, tc.eventName, tc.payload, tc.key))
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
}

func TestServiceListAndGet(t *testing.T) {
	pool := testutil.NewPostgres(t)
	service := NewService(pool)
	ctx := context.Background()
	acme := createTenant(t, pool, "Acme")
	globex := createTenant(t, pool, "Globex")

	var acmeIDs []uuid.UUID
	for i, name := range []string{"order.created", "order.paid", "order.created", "order.paid", "order.created"} {
		event, _, err := service.Ingest(ctx, input(acme, name, `{"n": `+string(rune('0'+i))+`}`, ""))
		if err != nil {
			t.Fatalf("Ingest() returned error: %v", err)
		}
		acmeIDs = append(acmeIDs, event.ID)
	}
	globexEvent, _, err := service.Ingest(ctx, input(globex, "order.created", `{}`, ""))
	if err != nil {
		t.Fatalf("Ingest() returned error: %v", err)
	}

	t.Run("lists newest first, only the organization's own events", func(t *testing.T) {
		events, err := service.List(ctx, acme.orgID, ListParams{Limit: 50})
		if err != nil {
			t.Fatalf("List() returned error: %v", err)
		}
		if len(events) != len(acmeIDs) {
			t.Fatalf("got %d events, want %d", len(events), len(acmeIDs))
		}
		for i, event := range events {
			if want := acmeIDs[len(acmeIDs)-1-i]; event.ID != want {
				t.Errorf("events[%d] = %v, want %v", i, event.ID, want)
			}
			if event.ID == globexEvent.ID {
				t.Error("acme's list contains globex's event")
			}
		}
	})

	t.Run("includes the idempotency key when one was sent", func(t *testing.T) {
		tenant := createTenant(t, pool, "Keys")
		if _, _, err := service.Ingest(ctx, input(tenant, "order.created", `{}`, "order-42")); err != nil {
			t.Fatalf("Ingest() returned error: %v", err)
		}
		if _, _, err := service.Ingest(ctx, input(tenant, "order.created", `{}`, "")); err != nil {
			t.Fatalf("Ingest() returned error: %v", err)
		}
		events, err := service.List(ctx, tenant.orgID, ListParams{Limit: 50})
		if err != nil {
			t.Fatalf("List() returned error: %v", err)
		}
		if len(events) != 2 || events[0].IdempotencyKey != nil || events[1].IdempotencyKey == nil || *events[1].IdempotencyKey != "order-42" {
			t.Errorf("events = %+v, want the key on the first event only", events)
		}
	})

	t.Run("filters by event name", func(t *testing.T) {
		events, err := service.List(ctx, acme.orgID, ListParams{EventName: "order.paid", Limit: 50})
		if err != nil {
			t.Fatalf("List() returned error: %v", err)
		}
		if len(events) != 2 {
			t.Fatalf("got %d events, want 2", len(events))
		}
		for _, event := range events {
			if event.EventName != "order.paid" {
				t.Errorf("event name = %q, want order.paid", event.EventName)
			}
		}
	})

	t.Run("pages with a cursor", func(t *testing.T) {
		firstPage, err := service.List(ctx, acme.orgID, ListParams{Limit: 2})
		if err != nil {
			t.Fatalf("List() returned error: %v", err)
		}
		cursor := firstPage[len(firstPage)-1].ID
		secondPage, err := service.List(ctx, acme.orgID, ListParams{Before: &cursor, Limit: 2})
		if err != nil {
			t.Fatalf("List() returned error: %v", err)
		}
		if len(secondPage) != 2 || secondPage[0].ID != acmeIDs[2] || secondPage[1].ID != acmeIDs[1] {
			t.Errorf("second page = %+v, want events 3 and 2", secondPage)
		}
	})

	t.Run("cannot get another organization's event", func(t *testing.T) {
		if _, err := service.Get(ctx, acme.orgID, globexEvent.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("error = %v, want ErrNotFound", err)
		}
	})
}
