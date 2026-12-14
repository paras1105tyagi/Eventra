package workflows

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

var (
	testOrgID  = uuid.MustParse("01a27310-0788-7cf5-ac8c-494b7d9f6270")
	testUserID = uuid.MustParse("01a27310-0788-7cf5-ac8c-494b7d9f6271")
)

type fakeService struct {
	workflow   Workflow
	err        error
	gotOrg     uuid.UUID
	gotUser    uuid.UUID
	gotInput   Input
	gotEnabled *bool
	gotVersion int
	calls      []string
}

func (f *fakeService) record(name string, orgID uuid.UUID) {
	f.calls = append(f.calls, name)
	f.gotOrg = orgID
}

func (f *fakeService) Create(ctx context.Context, orgID, userID uuid.UUID, in Input) (Workflow, error) {
	f.record("Create", orgID)
	f.gotUser, f.gotInput = userID, in
	return f.workflow, f.err
}

func (f *fakeService) Update(ctx context.Context, orgID, userID, workflowID uuid.UUID, in Input) (Workflow, error) {
	f.record("Update", orgID)
	f.gotUser, f.gotInput = userID, in
	return f.workflow, f.err
}

func (f *fakeService) Activate(ctx context.Context, orgID, workflowID uuid.UUID, version int) (Workflow, error) {
	f.record("Activate", orgID)
	f.gotVersion = version
	return f.workflow, f.err
}

func (f *fakeService) Get(ctx context.Context, orgID, workflowID uuid.UUID) (Workflow, error) {
	f.record("Get", orgID)
	return f.workflow, f.err
}

func (f *fakeService) List(ctx context.Context, orgID uuid.UUID) ([]Workflow, error) {
	f.record("List", orgID)
	return []Workflow{f.workflow}, f.err
}

func (f *fakeService) ListVersions(ctx context.Context, orgID, workflowID uuid.UUID) ([]Version, error) {
	f.record("ListVersions", orgID)
	return []Version{f.workflow.ActiveVersion}, f.err
}

func (f *fakeService) SetEnabled(ctx context.Context, orgID, workflowID uuid.UUID, enabled bool) (Workflow, error) {
	f.record("SetEnabled", orgID)
	f.gotEnabled = &enabled
	return f.workflow, f.err
}

func (f *fakeService) Archive(ctx context.Context, orgID, workflowID uuid.UUID) error {
	f.record("Archive", orgID)
	return f.err
}

func serve(t *testing.T, service workflowService, role, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	ctx := auth.ContextWithMembership(req.Context(), auth.Membership{Organization: auth.Organization{ID: testOrgID}, Role: role})
	ctx = auth.ContextWithUser(ctx, auth.User{ID: testUserID})
	rec := httptest.NewRecorder()
	NewHandler(service, slog.New(slog.NewTextHandler(io.Discard, nil))).Routes().ServeHTTP(rec, req.WithContext(ctx))
	return rec
}

func sampleWorkflow() Workflow {
	return Workflow{
		ID:      uuid.New(),
		Name:    "New orders",
		Enabled: true,
		ActiveVersion: Version{
			Number:    2,
			EventName: "order.created",
			Actions:   []Action{{Type: "webhook", Config: json.RawMessage(`{"url":"https://a.com"}`)}},
		},
	}
}

const validBody = `{"name":"New orders","event_name":"order.created","actions":[{"type":"webhook","config":{"url":"https://a.com"}}]}`

func TestCreate(t *testing.T) {
	service := &fakeService{workflow: sampleWorkflow()}
	rec := serve(t, service, auth.RoleOwner, http.MethodPost, "/", validBody)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body: %s)", rec.Code, rec.Body.String())
	}
	if service.gotOrg != testOrgID || service.gotUser != testUserID {
		t.Errorf("service called with org %v user %v, want the caller's", service.gotOrg, service.gotUser)
	}
	if service.gotInput.EventName != "order.created" || len(service.gotInput.Actions) != 1 || service.gotInput.Actions[0].Type != "webhook" {
		t.Errorf("input = %+v, want the decoded request", service.gotInput)
	}

	var body workflowResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.ActiveVersion.Version != 2 || body.ActiveVersion.Actions[0].Type != "webhook" {
		t.Errorf("body = %+v, want the active version", body)
	}
}

func TestMembersCanReadButNotWrite(t *testing.T) {
	id := uuid.NewString()

	tests := []struct {
		method     string
		path       string
		body       string
		wantStatus int
	}{
		{method: http.MethodGet, path: "/", wantStatus: http.StatusOK},
		{method: http.MethodGet, path: "/" + id, wantStatus: http.StatusOK},
		{method: http.MethodGet, path: "/" + id + "/versions", wantStatus: http.StatusOK},
		{method: http.MethodPost, path: "/", body: validBody, wantStatus: http.StatusForbidden},
		{method: http.MethodPut, path: "/" + id, body: validBody, wantStatus: http.StatusForbidden},
		{method: http.MethodPatch, path: "/" + id, body: `{"enabled":false}`, wantStatus: http.StatusForbidden},
		{method: http.MethodDelete, path: "/" + id, wantStatus: http.StatusForbidden},
		{method: http.MethodPost, path: "/" + id + "/versions/1/activate", wantStatus: http.StatusForbidden},
	}

	for _, tc := range tests {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			service := &fakeService{workflow: sampleWorkflow()}
			rec := serve(t, service, auth.RoleMember, tc.method, tc.path, tc.body)
			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantStatus == http.StatusForbidden && len(service.calls) != 0 {
				t.Errorf("service was called (%v) for a forbidden request", service.calls)
			}
		})
	}
}

func TestErrorMapping(t *testing.T) {
	id := uuid.NewString()

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		err        error
		wantStatus int
	}{
		{name: "validation", method: http.MethodPost, path: "/", body: validBody, err: &ValidationError{Field: "actions[0]", Message: "bad"}, wantStatus: http.StatusBadRequest},
		{name: "not found", method: http.MethodGet, path: "/" + id, err: ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "version not found", method: http.MethodPost, path: "/" + id + "/versions/7/activate", err: ErrVersionNotFound, wantStatus: http.StatusNotFound},
		{name: "malformed workflow id", method: http.MethodGet, path: "/nope", wantStatus: http.StatusNotFound},
		{name: "malformed version", method: http.MethodPost, path: "/" + id + "/versions/abc/activate", wantStatus: http.StatusNotFound},
		{name: "version zero", method: http.MethodPost, path: "/" + id + "/versions/0/activate", wantStatus: http.StatusNotFound},
		{name: "version overflow", method: http.MethodPost, path: "/" + id + "/versions/99999999999/activate", wantStatus: http.StatusNotFound},
		{name: "patch without enabled", method: http.MethodPatch, path: "/" + id, body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "unknown field", method: http.MethodPost, path: "/", body: `{"name":"x","trigger":"y"}`, wantStatus: http.StatusBadRequest},
		{name: "unexpected error", method: http.MethodGet, path: "/", err: io.ErrUnexpectedEOF, wantStatus: http.StatusInternalServerError},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(t, &fakeService{workflow: sampleWorkflow(), err: tc.err}, auth.RoleOwner, tc.method, tc.path, tc.body)
			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}

func TestSetEnabledAndActivate(t *testing.T) {
	id := uuid.NewString()

	service := &fakeService{workflow: sampleWorkflow()}
	if rec := serve(t, service, auth.RoleOwner, http.MethodPatch, "/"+id, `{"enabled":false}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH status = %d, want 200", rec.Code)
	}
	if service.gotEnabled == nil || *service.gotEnabled {
		t.Errorf("enabled = %v, want false", service.gotEnabled)
	}

	if rec := serve(t, service, auth.RoleOwner, http.MethodPost, "/"+id+"/versions/3/activate", ""); rec.Code != http.StatusOK {
		t.Fatalf("activate status = %d, want 200", rec.Code)
	}
	if service.gotVersion != 3 {
		t.Errorf("version = %d, want 3", service.gotVersion)
	}

	if rec := serve(t, service, auth.RoleOwner, http.MethodDelete, "/"+id, ""); rec.Code != http.StatusNoContent {
		t.Errorf("DELETE status = %d, want 204", rec.Code)
	}
}
