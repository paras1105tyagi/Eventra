package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func findCookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestLoginSetsSecureSessionCookie(t *testing.T) {
	service := &fakeService{
		user:        User{ID: uuid.New(), Email: "owner@acme.com"},
		session:     Session{Token: "raw-session-token", ExpiresAt: time.Now().Add(SessionTTL)},
		memberships: []Membership{{Organization: Organization{ID: uuid.New(), Name: "Acme"}, Role: RoleOwner}},
	}
	handler := newTestHandler(service)

	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"email":"owner@acme.com","password":"a-strong-password"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "previous-token"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusOK, rec.Body.String())
	}

	cookie := findCookie(rec, SessionCookieName)
	if cookie == nil {
		t.Fatal("session cookie not set")
	}
	if cookie.Value != "raw-session-token" {
		t.Errorf("cookie value = %q, want the session token", cookie.Value)
	}
	if !cookie.HttpOnly {
		t.Error("cookie is not HttpOnly")
	}
	if !cookie.Secure {
		t.Error("cookie is not Secure")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("SameSite = %v, want Lax", cookie.SameSite)
	}
	if cookie.Path != "/" {
		t.Errorf("Path = %q, want /", cookie.Path)
	}
	if cookie.MaxAge <= 0 {
		t.Errorf("MaxAge = %d, want positive", cookie.MaxAge)
	}

	if len(service.loggedOut) != 1 || service.loggedOut[0] != "previous-token" {
		t.Errorf("revoked sessions = %v, want the previous session revoked on login", service.loggedOut)
	}

	var body meResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body.Organizations) != 1 || body.Organizations[0].Role != RoleOwner {
		t.Errorf("organizations = %+v, want one owner membership", body.Organizations)
	}
	if strings.Contains(rec.Body.String(), "raw-session-token") {
		t.Error("response body contains the session token, want it only in the cookie")
	}
}

func TestLoginInvalidCredentials(t *testing.T) {
	handler := newTestHandler(&fakeService{loginErr: ErrInvalidCredentials})

	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"email":"a@example.com","password":"wrong"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	if code := errorCode(t, rec); code != "invalid_credentials" {
		t.Errorf("error code = %q, want invalid_credentials", code)
	}
	if findCookie(rec, SessionCookieName) != nil {
		t.Error("session cookie set on failed login")
	}
}

func TestLogoutRevokesSessionAndClearsCookie(t *testing.T) {
	service := &fakeService{}
	handler := newTestHandler(service)

	req := httptest.NewRequest(http.MethodPost, "/logout", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "token-to-revoke"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if len(service.loggedOut) != 1 || service.loggedOut[0] != "token-to-revoke" {
		t.Errorf("revoked sessions = %v, want [token-to-revoke]", service.loggedOut)
	}
	cookie := findCookie(rec, SessionCookieName)
	if cookie == nil || cookie.MaxAge >= 0 {
		t.Errorf("cookie = %+v, want it cleared with a negative MaxAge", cookie)
	}
}

func TestMe(t *testing.T) {
	userID := uuid.New()

	tests := []struct {
		name       string
		cookie     string
		authErr    error
		wantStatus int
	}{
		{name: "no cookie", cookie: "", wantStatus: http.StatusUnauthorized},
		{name: "invalid session", cookie: "unknown", authErr: ErrUnauthenticated, wantStatus: http.StatusUnauthorized},
		{name: "valid session", cookie: "valid", wantStatus: http.StatusOK},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeService{
				authUser:    User{ID: userID, Email: "owner@acme.com"},
				authErr:     tc.authErr,
				memberships: []Membership{{Organization: Organization{ID: uuid.New(), Name: "Acme"}, Role: RoleOwner}},
			}
			handler := newTestHandler(service)

			req := httptest.NewRequest(http.MethodGet, "/me", nil)
			if tc.cookie != "" {
				req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: tc.cookie})
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantStatus != http.StatusOK {
				return
			}

			var body meResponse
			if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if body.User.ID != userID {
				t.Errorf("user id = %v, want %v", body.User.ID, userID)
			}
		})
	}
}

func TestLoginKeepsPreviousSessionWhenItFails(t *testing.T) {
	service := &fakeService{
		user:    User{ID: uuid.New(), Email: "owner@acme.com"},
		session: Session{Token: "raw-session-token", ExpiresAt: time.Now().Add(SessionTTL)},
		listErr: errors.New("database unavailable"),
	}
	handler := newTestHandler(service)

	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"email":"owner@acme.com","password":"a-strong-password"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "previous-token"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if len(service.loggedOut) != 0 {
		t.Errorf("revoked sessions = %v, want the previous session kept when login fails", service.loggedOut)
	}
}
