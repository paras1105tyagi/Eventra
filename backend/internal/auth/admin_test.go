package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequirePlatformAdmin(t *testing.T) {
	tests := []struct {
		name     string
		user     *User
		wantCode int
	}{
		{name: "platform admin passes", user: &User{IsPlatformAdmin: true}, wantCode: http.StatusOK},
		{name: "regular user is hidden from", user: &User{}, wantCode: http.StatusNotFound},
		{name: "no user fails closed", user: nil, wantCode: http.StatusNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.user != nil {
				req = req.WithContext(ContextWithUser(req.Context(), *tc.user))
			}
			rec := httptest.NewRecorder()
			RequirePlatformAdmin(next).ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantCode)
			}
		})
	}
}
