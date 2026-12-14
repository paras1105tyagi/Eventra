package apikeys

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

type fakeAuthenticator struct {
	principal Principal
	err       error
	gotKey    string
}

func (f *fakeAuthenticator) Authenticate(ctx context.Context, key string) (Principal, error) {
	f.gotKey = key
	return f.principal, f.err
}

func TestRequireAPIKey(t *testing.T) {
	orgID := uuid.New()

	tests := []struct {
		name       string
		header     string
		authErr    error
		wantStatus int
		wantKey    string
	}{
		{name: "valid key", header: "Bearer eventra_abc", wantStatus: http.StatusOK, wantKey: "eventra_abc"},
		{name: "scheme is case-insensitive", header: "bearer eventra_abc", wantStatus: http.StatusOK, wantKey: "eventra_abc"},
		{name: "missing header", header: "", wantStatus: http.StatusUnauthorized},
		{name: "wrong scheme", header: "Basic eventra_abc", wantStatus: http.StatusUnauthorized},
		{name: "empty token", header: "Bearer ", wantStatus: http.StatusUnauthorized},
		{name: "unknown or revoked key", header: "Bearer eventra_abc", authErr: ErrInvalidKey, wantStatus: http.StatusUnauthorized, wantKey: "eventra_abc"},
		{name: "database error", header: "Bearer eventra_abc", authErr: errors.New("db down"), wantStatus: http.StatusInternalServerError, wantKey: "eventra_abc"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			authenticator := &fakeAuthenticator{principal: Principal{KeyID: uuid.New(), OrganizationID: orgID}, err: tc.authErr}
			var gotOrg uuid.UUID
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				principal, _ := PrincipalFromContext(r.Context())
				gotOrg = principal.OrganizationID
			})
			handler := RequireAPIKey(authenticator, slog.New(slog.NewTextHandler(io.Discard, nil)))(next)

			req := httptest.NewRequest(http.MethodPost, "/", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if authenticator.gotKey != tc.wantKey {
				t.Errorf("authenticated key = %q, want %q", authenticator.gotKey, tc.wantKey)
			}
			if tc.wantStatus == http.StatusOK && gotOrg != orgID {
				t.Errorf("principal org = %v, want %v", gotOrg, orgID)
			}
		})
	}
}
