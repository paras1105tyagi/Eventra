package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func TestRequireOrganizationMember(t *testing.T) {
	orgID := uuid.New()

	tests := []struct {
		name       string
		path       string
		memberErr  error
		wantStatus int
	}{
		{name: "member", path: "/orgs/" + orgID.String() + "/thing", wantStatus: http.StatusOK},
		{name: "not a member", path: "/orgs/" + orgID.String() + "/thing", memberErr: ErrNotMember, wantStatus: http.StatusNotFound},
		{name: "malformed org id", path: "/orgs/not-a-uuid/thing", wantStatus: http.StatusNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeService{
				authUser:   User{ID: uuid.New()},
				membership: Membership{Organization: Organization{ID: orgID}, Role: RoleOwner},
				memberErr:  tc.memberErr,
			}
			handler := NewHandler(service, testLogger(), true)

			var gotOrg uuid.UUID
			router := chi.NewRouter()
			router.Route("/orgs/{orgID}", func(r chi.Router) {
				r.Use(handler.RequireSession, handler.RequireOrganizationMember)
				r.Get("/thing", func(w http.ResponseWriter, r *http.Request) {
					membership, _ := MembershipFromContext(r.Context())
					gotOrg = membership.Organization.ID
					w.WriteHeader(http.StatusOK)
				})
			})

			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "valid"})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantStatus == http.StatusOK && gotOrg != orgID {
				t.Errorf("membership org = %v, want %v", gotOrg, orgID)
			}
		})
	}
}

func TestRequireOwner(t *testing.T) {
	tests := []struct {
		name       string
		membership *Membership
		wantStatus int
	}{
		{name: "owner", membership: &Membership{Role: RoleOwner}, wantStatus: http.StatusOK},
		{name: "member", membership: &Membership{Role: RoleMember}, wantStatus: http.StatusForbidden},
		{name: "no membership in context", membership: nil, wantStatus: http.StatusForbidden},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler := RequireOwner(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			if tc.membership != nil {
				req = req.WithContext(ContextWithMembership(req.Context(), *tc.membership))
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}
