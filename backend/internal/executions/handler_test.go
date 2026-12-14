package executions

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/paras1105tyagi/eventra/backend/internal/auth"
)

var testOrgID = uuid.MustParse("01a27310-0788-7cf5-ac8c-494b7d9f6270")

type fakeService struct {
	list      []Execution
	execution Execution
	err       error
	gotOrg    uuid.UUID
	gotParams ListParams
	retried   bool
}

func (f *fakeService) List(ctx context.Context, orgID uuid.UUID, params ListParams) ([]Execution, error) {
	f.gotOrg, f.gotParams = orgID, params
	return f.list, f.err
}

func (f *fakeService) Get(ctx context.Context, orgID, executionID uuid.UUID) (Execution, error) {
	f.gotOrg = orgID
	return f.execution, f.err
}

func (f *fakeService) Retry(ctx context.Context, orgID, executionID uuid.UUID) (Execution, error) {
	f.gotOrg = orgID
	f.retried = true
	return f.execution, f.err
}

func serve(t *testing.T, service executionService, path string) *httptest.ResponseRecorder {
	t.Helper()
	return serveAs(t, service, http.MethodGet, path, auth.RoleMember)
}

func serveAs(t *testing.T, service executionService, method, path, role string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	ctx := auth.ContextWithMembership(req.Context(), auth.Membership{Organization: auth.Organization{ID: testOrgID}, Role: role})
	rec := httptest.NewRecorder()
	NewHandler(service, slog.New(slog.NewTextHandler(io.Discard, nil))).Routes().ServeHTTP(rec, req.WithContext(ctx))
	return rec
}

func TestListParamsAndPagination(t *testing.T) {
	eventID := uuid.New()
	items := []Execution{{ID: uuid.New()}, {ID: uuid.New()}, {ID: uuid.New()}}
	service := &fakeService{list: items}

	rec := serve(t, service, "/?limit=2&status=failed&event_id="+eventID.String())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	p := service.gotParams
	if service.gotOrg != testOrgID || p.Limit != 3 || p.Status != "failed" || p.EventID == nil || *p.EventID != eventID {
		t.Errorf("service called with org %v params %+v", service.gotOrg, p)
	}

	var body listResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Executions) != 2 || body.NextCursor == nil || *body.NextCursor != items[1].ID {
		t.Errorf("body = %+v, want 2 executions and a cursor", body)
	}
}

func TestListRejectsBadParams(t *testing.T) {
	for _, query := range []string{"?status=done", "?limit=0", "?limit=101", "?cursor=nope", "?event_id=nope"} {
		t.Run(query, func(t *testing.T) {
			if rec := serve(t, &fakeService{}, "/"+query); rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
		})
	}
}

func TestGet(t *testing.T) {
	lastError := "webhook returned status 503"
	found := Execution{ID: uuid.New(), ActionRuns: []ActionRun{{Type: "webhook", Config: json.RawMessage(`{"url":"https://a.com"}`), Status: StatusFailed, LastError: &lastError}}}

	tests := []struct {
		name       string
		path       string
		err        error
		wantStatus int
	}{
		{name: "found", path: "/" + uuid.NewString(), wantStatus: http.StatusOK},
		{name: "not found or other org", path: "/" + uuid.NewString(), err: ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "malformed id", path: "/nope", wantStatus: http.StatusNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(t, &fakeService{execution: found, err: tc.err}, tc.path)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantStatus == http.StatusOK && !strings.Contains(rec.Body.String(), `"last_error":"webhook returned status 503"`) {
				t.Errorf("body = %s, want the action runs", rec.Body.String())
			}
		})
	}
}

func TestRetry(t *testing.T) {
	failed := Execution{ID: uuid.New(), Status: StatusRunning, ActionRuns: []ActionRun{{Type: "webhook", Status: StatusPending, Attempts: 5, MaxAttempts: 10}}}

	tests := []struct {
		name       string
		role       string
		path       string
		err        error
		wantStatus int
		wantCalled bool
	}{
		{name: "owner retries a failed execution", role: auth.RoleOwner, path: "/" + uuid.NewString() + "/retry", wantStatus: http.StatusAccepted, wantCalled: true},
		{name: "members cannot retry", role: auth.RoleMember, path: "/" + uuid.NewString() + "/retry", wantStatus: http.StatusForbidden},
		{name: "execution that has not failed", role: auth.RoleOwner, path: "/" + uuid.NewString() + "/retry", err: ErrNotRetryable, wantStatus: http.StatusConflict, wantCalled: true},
		{name: "not found or other org", role: auth.RoleOwner, path: "/" + uuid.NewString() + "/retry", err: ErrNotFound, wantStatus: http.StatusNotFound, wantCalled: true},
		{name: "malformed id", role: auth.RoleOwner, path: "/nope/retry", wantStatus: http.StatusNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeService{execution: failed, err: tc.err}
			rec := serveAs(t, service, http.MethodPost, tc.path, tc.role)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if service.retried != tc.wantCalled {
				t.Errorf("service called = %v, want %v", service.retried, tc.wantCalled)
			}
			if tc.wantStatus == http.StatusAccepted && !strings.Contains(rec.Body.String(), `"max_attempts":10`) {
				t.Errorf("body = %s, want the reopened execution", rec.Body.String())
			}
		})
	}
}
