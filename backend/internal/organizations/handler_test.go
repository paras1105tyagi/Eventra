package organizations

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/paras1105tyagi/eventra/backend/internal/auth"
)

type fakeService struct {
	renamedOrg uuid.UUID
	renamedTo  string
	err        error
}

func (f *fakeService) Rename(ctx context.Context, orgID uuid.UUID, name string) (Organization, error) {
	f.renamedOrg, f.renamedTo = orgID, name
	if f.err != nil {
		return Organization{}, f.err
	}
	return Organization{ID: orgID, Name: name, CreatedAt: time.Now()}, nil
}

func (f *fakeService) Members(ctx context.Context, orgID uuid.UUID) ([]Member, error) {
	return []Member{{UserID: uuid.New(), Email: "owner@acme.com", Role: "owner", JoinedAt: time.Now()}}, nil
}

func serve(service *fakeService, orgID uuid.UUID, role, method, path, body string) *httptest.ResponseRecorder {
	h := NewHandler(service, slog.New(slog.NewTextHandler(io.Discard, nil)))
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m := auth.Membership{Organization: auth.Organization{ID: orgID}, Role: role}
			next.ServeHTTP(w, r.WithContext(auth.ContextWithMembership(r.Context(), m)))
		})
	})
	router.Get("/members", h.ListMembers)
	router.With(auth.RequireOwner).Patch("/", h.Rename)

	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestRename(t *testing.T) {
	orgID := uuid.New()
	tests := []struct {
		name       string
		role       string
		body       string
		err        error
		wantStatus int
	}{
		{name: "owner renames", role: auth.RoleOwner, body: `{"name":"Acme Retail"}`, wantStatus: http.StatusOK},
		{name: "member cannot rename", role: auth.RoleMember, body: `{"name":"Acme Retail"}`, wantStatus: http.StatusForbidden},
		{name: "invalid name", role: auth.RoleOwner, body: `{"name":""}`, err: ErrInvalidName, wantStatus: http.StatusBadRequest},
		{name: "malformed json", role: auth.RoleOwner, body: `{"name":`, wantStatus: http.StatusBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeService{err: tc.err}
			rec := serve(service, orgID, tc.role, http.MethodPatch, "/", tc.body)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantStatus == http.StatusOK {
				if service.renamedOrg != orgID || !strings.Contains(rec.Body.String(), `"name":"Acme Retail"`) {
					t.Errorf("renamed %v to %q, body %s", service.renamedOrg, service.renamedTo, rec.Body.String())
				}
			}
			if tc.role == auth.RoleMember && service.renamedTo != "" {
				t.Error("service was called for a member")
			}
		})
	}
}

func TestListMembers(t *testing.T) {
	rec := serve(&fakeService{}, uuid.New(), auth.RoleMember, http.MethodGet, "/members", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"email":"owner@acme.com"`) {
		t.Errorf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}
