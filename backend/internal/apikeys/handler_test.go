package apikeys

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

	"github.com/google/uuid"

	"github.com/paras1105tyagi/eventra/backend/internal/auth"
)

type fakeKeyService struct {
	created   CreatedKey
	keys      []APIKey
	revokeErr error
	gotOrg    uuid.UUID
}

func (f *fakeKeyService) Create(ctx context.Context, orgID uuid.UUID, name string) (CreatedKey, error) {
	f.gotOrg = orgID
	return f.created, nil
}

func (f *fakeKeyService) List(ctx context.Context, orgID uuid.UUID) ([]APIKey, error) {
	f.gotOrg = orgID
	return f.keys, nil
}

func (f *fakeKeyService) Revoke(ctx context.Context, orgID, keyID uuid.UUID) error {
	f.gotOrg = orgID
	return f.revokeErr
}

type withMembership struct {
	membership auth.Membership
	next       http.Handler
}

func (m withMembership) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.next.ServeHTTP(w, r.WithContext(auth.ContextWithMembership(r.Context(), m.membership)))
}

func serve(t *testing.T, service keyService, role, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	membership := auth.Membership{Organization: auth.Organization{ID: uuid.MustParse("01a27310-0788-7cf5-ac8c-494b7d9f6270")}, Role: role}
	handler := withMembership{membership: membership, next: NewHandler(service, logger).Routes()}

	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestCreateShowsKeyOnceToOwner(t *testing.T) {
	service := &fakeKeyService{created: CreatedKey{
		APIKey: APIKey{ID: uuid.New(), Name: "Production", Prefix: "eventra_Xk9fQ2hh", CreatedAt: time.Now()},
		Secret: "eventra_Xk9fQ2hhFULLSECRET",
	}}

	rec := serve(t, service, auth.RoleOwner, http.MethodPost, "/", `{"name":"Production"}`)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusCreated, rec.Body.String())
	}
	var body createdKeyResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Key != "eventra_Xk9fQ2hhFULLSECRET" {
		t.Errorf("key = %q, want the full secret on creation", body.Key)
	}
	if service.gotOrg.String() != "01a27310-0788-7cf5-ac8c-494b7d9f6270" {
		t.Errorf("service called with org %v, want the org from the membership", service.gotOrg)
	}
}

func TestListNeverReturnsSecrets(t *testing.T) {
	service := &fakeKeyService{keys: []APIKey{{ID: uuid.New(), Name: "Production", Prefix: "eventra_Xk9fQ2hh", CreatedAt: time.Now()}}}

	rec := serve(t, service, auth.RoleMember, http.MethodGet, "/", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if strings.Contains(rec.Body.String(), `"key"`) {
		t.Errorf("list response contains a key field: %s", rec.Body.String())
	}
}

func TestOnlyOwnersCanManageKeys(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "create", method: http.MethodPost, path: "/", body: `{"name":"x"}`},
		{name: "revoke", method: http.MethodDelete, path: "/" + uuid.NewString(), body: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(t, &fakeKeyService{}, auth.RoleMember, tc.method, tc.path, tc.body)
			if rec.Code != http.StatusForbidden {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusForbidden)
			}
		})
	}
}

func TestRevoke(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		revokeErr  error
		wantStatus int
	}{
		{name: "success", path: "/" + uuid.NewString(), wantStatus: http.StatusNoContent},
		{name: "unknown or other org's key", path: "/" + uuid.NewString(), revokeErr: ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "malformed id", path: "/not-a-uuid", wantStatus: http.StatusNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(t, &fakeKeyService{revokeErr: tc.revokeErr}, auth.RoleOwner, http.MethodDelete, tc.path, "")
			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}
