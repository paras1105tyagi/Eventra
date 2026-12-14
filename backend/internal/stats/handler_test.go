package stats

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/paras1105tyagi/eventra/backend/internal/auth"
)

type fakeService struct {
	gotOrg   uuid.UUID
	gotRange Range
}

func (f *fakeService) Organization(ctx context.Context, orgID uuid.UUID, r Range) (Overview, error) {
	f.gotOrg, f.gotRange = orgID, r
	return Overview{Range: r, Totals: Totals{Succeeded: 3, Failed: 1}}, nil
}

func (f *fakeService) Platform(ctx context.Context, r Range) (Overview, error) {
	f.gotRange = r
	return Overview{Range: r, Organizations: []OrganizationStat{{Name: "Acme", Succeeded: 1, Failed: 1}}}, nil
}

func TestOrganizationHandler(t *testing.T) {
	orgID := uuid.New()
	tests := []struct {
		query      string
		wantStatus int
		wantRange  string
	}{
		{query: "", wantStatus: http.StatusOK, wantRange: "24h"},
		{query: "?range=1h", wantStatus: http.StatusOK, wantRange: "1h"},
		{query: "?range=7d", wantStatus: http.StatusOK, wantRange: "7d"},
		{query: "?range=forever", wantStatus: http.StatusBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.query, func(t *testing.T) {
			service := &fakeService{}
			req := httptest.NewRequest(http.MethodGet, "/"+tc.query, nil)
			req = req.WithContext(auth.ContextWithMembership(req.Context(), auth.Membership{Organization: auth.Organization{ID: orgID}, Role: auth.RoleMember}))
			rec := httptest.NewRecorder()
			NewHandler(service, slog.New(slog.NewTextHandler(io.Discard, nil))).OrgRoutes().ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantStatus != http.StatusOK {
				return
			}
			if service.gotOrg != orgID || service.gotRange.Name != tc.wantRange {
				t.Errorf("service called with org %v range %q", service.gotOrg, service.gotRange.Name)
			}
			body := rec.Body.String()
			if !strings.Contains(body, `"success_rate":0.75`) {
				t.Errorf("body = %s, want a 0.75 success rate", body)
			}
			if !strings.Contains(body, `"workflows":[]`) || !strings.Contains(body, `"failing_actions":[]`) {
				t.Errorf("body = %s, want empty lists present, not omitted", body)
			}
			if strings.Contains(body, `"organizations"`) {
				t.Errorf("body = %s, organization stats must not list other organizations", body)
			}
		})
	}
}

func TestPlatformHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/stats?range=1h", nil)
	rec := httptest.NewRecorder()
	NewHandler(&fakeService{}, slog.New(slog.NewTextHandler(io.Discard, nil))).AdminRoutes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"name":"Acme"`) || !strings.Contains(body, `"success_rate":0.5`) || !strings.Contains(body, `"success_rate":null`) {
		t.Errorf("body = %s, want the organization with its rate and a null overall rate", body)
	}
	if strings.Contains(body, `"workflows"`) || strings.Contains(body, `"failing_actions"`) {
		t.Errorf("body = %s, platform stats must not expose tenant workflows or action targets", body)
	}
}
