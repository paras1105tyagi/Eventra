package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdminPassword(t *testing.T) {
	tests := []struct {
		name       string
		appEnv     string
		configured string
		want       string
		wantErr    bool
	}{
		{name: "development default", appEnv: "development", want: defaultAdminPassword},
		{name: "unset environment default", want: defaultAdminPassword},
		{name: "development override", appEnv: "development", configured: "my-own-password", want: "my-own-password"},
		{name: "production private password", appEnv: "production", configured: "a-long-private-password", want: "a-long-private-password"},
		{name: "production missing", appEnv: "production", wantErr: true},
		{name: "production public default", appEnv: "production", configured: defaultAdminPassword, wantErr: true},
		{name: "production too short", appEnv: "production", configured: "short", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := adminPassword(tc.appEnv, tc.configured)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Errorf("adminPassword() = %q, %v; want %q, error %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}

func TestClientKeepsSecureSessionOverHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			http.SetCookie(w, &http.Cookie{Name: "eventra_session", Value: "token", Path: "/", HttpOnly: true, Secure: true})
			return
		}
		if cookie, err := r.Cookie("eventra_session"); err != nil || cookie.Value != "token" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer server.Close()

	api := newClient(server.URL)
	for _, path := range []string{"/login", "/stats", "/stats"} {
		if _, _, err := call[json.RawMessage](context.Background(), api, http.MethodGet, path, nil, nil); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
}
