package events

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/paras1105tyagi/eventra/backend/internal/apikeys"
	"github.com/paras1105tyagi/eventra/backend/internal/auth"
)

var testOrgID = uuid.MustParse("01a27310-0788-7cf5-ac8c-494b7d9f6270")

type fakeEventService struct {
	event     Event
	created   bool
	err       error
	events    []Event
	gotIngest IngestInput
	gotOrg    uuid.UUID
	gotParams ListParams
}

func (f *fakeEventService) Ingest(ctx context.Context, in IngestInput) (Event, bool, error) {
	f.gotIngest = in
	return f.event, f.created, f.err
}

func (f *fakeEventService) List(ctx context.Context, orgID uuid.UUID, params ListParams) ([]Event, error) {
	f.gotOrg = orgID
	f.gotParams = params
	return f.events, f.err
}

func (f *fakeEventService) Get(ctx context.Context, orgID, eventID uuid.UUID) (Event, error) {
	f.gotOrg = orgID
	return f.event, f.err
}

func newHandler(service eventService) *Handler {
	return NewHandler(service, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func ingest(t *testing.T, service eventService, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	keyID := uuid.New()
	req = req.WithContext(apikeys.ContextWithPrincipal(req.Context(), apikeys.Principal{KeyID: keyID, OrganizationID: testOrgID}))
	rec := httptest.NewRecorder()
	newHandler(service).IngestRoutes().ServeHTTP(rec, req)
	return rec
}

func TestIngest(t *testing.T) {
	stored := Event{ID: uuid.New(), EventName: "order.created", ReceivedAt: time.Now()}

	tests := []struct {
		name       string
		body       string
		created    bool
		err        error
		wantStatus int
		wantCode   string
	}{
		{name: "new event", body: `{"event_name":"order.created","payload":{}}`, created: true, wantStatus: http.StatusAccepted},
		{name: "replayed event", body: `{"event_name":"order.created","payload":{}}`, created: false, wantStatus: http.StatusOK},
		{name: "idempotency conflict", body: `{"event_name":"order.created","payload":{}}`, err: ErrIdempotencyConflict, wantStatus: http.StatusConflict, wantCode: "idempotency_conflict"},
		{name: "validation error", body: `{"event_name":"BAD","payload":{}}`, err: &ValidationError{Field: "event_name", Message: "bad"}, wantStatus: http.StatusBadRequest, wantCode: "validation_failed"},
		{name: "unknown field", body: `{"event_name":"a","payload":{},"extra":1}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_request"},
		{name: "body over 256 KB", body: `{"event_name":"a","payload":{"x":"` + strings.Repeat("x", 256<<10) + `"}}`, wantStatus: http.StatusRequestEntityTooLarge, wantCode: "invalid_request"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeEventService{event: stored, created: tc.created, err: tc.err}
			rec := ingest(t, service, tc.body, map[string]string{"Idempotency-Key": "order-1"})

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantCode != "" {
				var body struct {
					Error struct {
						Code string `json:"code"`
					} `json:"error"`
				}
				if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if body.Error.Code != tc.wantCode {
					t.Errorf("error code = %q, want %q", body.Error.Code, tc.wantCode)
				}
			}
		})
	}
}

func TestIngestUsesOrganizationFromAPIKey(t *testing.T) {
	service := &fakeEventService{created: true}
	ingest(t, service, `{"event_name":"order.created","payload":{"id":1}}`, map[string]string{"Idempotency-Key": "order-1"})

	if service.gotIngest.OrganizationID != testOrgID {
		t.Errorf("organization = %v, want the api key's organization %v", service.gotIngest.OrganizationID, testOrgID)
	}
	if service.gotIngest.IdempotencyKey != "order-1" {
		t.Errorf("idempotency key = %q, want order-1", service.gotIngest.IdempotencyKey)
	}
	if string(service.gotIngest.Payload) != `{"id":1}` {
		t.Errorf("payload = %s, want {\"id\":1}", service.gotIngest.Payload)
	}
}

func listRequest(t *testing.T, service eventService, query string) *httptest.ResponseRecorder {
	t.Helper()
	router := chi.NewRouter()
	router.Mount("/", newHandler(service).OrgRoutes())
	req := httptest.NewRequest(http.MethodGet, "/"+query, nil)
	req = req.WithContext(auth.ContextWithMembership(req.Context(), auth.Membership{Organization: auth.Organization{ID: testOrgID}, Role: auth.RoleMember}))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestListPagination(t *testing.T) {
	var events []Event
	for range 3 {
		events = append(events, Event{ID: uuid.New(), EventName: "a"})
	}

	tests := []struct {
		name       string
		returned   []Event
		wantLen    int
		wantCursor bool
	}{
		{name: "more pages", returned: events, wantLen: 2, wantCursor: true},
		{name: "last page", returned: events[:2], wantLen: 2, wantCursor: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeEventService{events: tc.returned}
			rec := listRequest(t, service, "?limit=2&event_name=a")

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
			}
			if service.gotParams.Limit != 3 || service.gotParams.EventName != "a" || service.gotOrg != testOrgID {
				t.Errorf("service called with org %v params %+v, want limit 3 (one extra), event_name a", service.gotOrg, service.gotParams)
			}

			var body listResponse
			if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if len(body.Events) != tc.wantLen {
				t.Errorf("events = %d, want %d", len(body.Events), tc.wantLen)
			}
			if (body.NextCursor != nil) != tc.wantCursor {
				t.Errorf("next_cursor = %v, want present: %v", body.NextCursor, tc.wantCursor)
			}
			if tc.wantCursor && *body.NextCursor != events[1].ID {
				t.Errorf("next_cursor = %v, want the last returned event %v", *body.NextCursor, events[1].ID)
			}
		})
	}
}

func TestListRejectsBadParams(t *testing.T) {
	for _, query := range []string{"?limit=0", "?limit=101", "?limit=abc", "?cursor=not-a-uuid", "?event_name=%00", "?event_name=%FF", "?event_name=has%20space"} {
		t.Run(query, func(t *testing.T) {
			rec := listRequest(t, &fakeEventService{}, query)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
		})
	}
}

func TestGet(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		err        error
		wantStatus int
	}{
		{name: "found", path: uuid.NewString(), wantStatus: http.StatusOK},
		{name: "not found or other org", path: uuid.NewString(), err: ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "malformed id", path: "nope", wantStatus: http.StatusNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeEventService{event: Event{ID: uuid.New(), Payload: json.RawMessage(`{"a":1}`)}, err: tc.err}
			rec := listRequest(t, service, tc.path)
			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantStatus == http.StatusOK && !strings.Contains(rec.Body.String(), `"payload":{"a":1}`) {
				t.Errorf("body = %s, want the payload", rec.Body.String())
			}
		})
	}
}
