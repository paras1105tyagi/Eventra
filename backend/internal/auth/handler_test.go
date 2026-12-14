package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeService struct {
	user        User
	org         Organization
	err         error
	got         RegisterInput
	session     Session
	loginErr    error
	authUser    User
	authErr     error
	memberships []Membership
	listErr     error
	loggedOut   []string
	membership  Membership
	memberErr   error
}

func (f *fakeService) Register(ctx context.Context, in RegisterInput) (User, Organization, error) {
	f.got = in
	return f.user, f.org, f.err
}

func (f *fakeService) Login(ctx context.Context, email, password string) (User, Session, error) {
	return f.user, f.session, f.loginErr
}

func (f *fakeService) Authenticate(ctx context.Context, token string) (User, error) {
	return f.authUser, f.authErr
}

func (f *fakeService) Logout(ctx context.Context, token string) error {
	f.loggedOut = append(f.loggedOut, token)
	return nil
}

func (f *fakeService) ListOrganizations(ctx context.Context, userID uuid.UUID) ([]Membership, error) {
	return f.memberships, f.listErr
}

func (f *fakeService) GetMembership(ctx context.Context, orgID, userID uuid.UUID) (Membership, error) {
	return f.membership, f.memberErr
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestHandler(service authService) http.Handler {
	return NewHandler(service, testLogger(), true).Routes()
}

func postRegister(t *testing.T, handler http.Handler, contentType, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	return body.Error.Code
}

func TestRegisterSuccess(t *testing.T) {
	service := &fakeService{
		user: User{ID: uuid.New(), Email: "owner@acme.com", CreatedAt: time.Now()},
		org:  Organization{ID: uuid.New(), Name: "Acme", CreatedAt: time.Now()},
	}
	handler := newTestHandler(service)

	rec := postRegister(t, handler, "application/json",
		`{"email":"owner@acme.com","password":"a-strong-password","organization_name":"Acme"}`)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if service.got.OrganizationName != "Acme" || service.got.Password != "a-strong-password" {
		t.Errorf("service received %+v, want the request fields", service.got)
	}

	var body registerResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.User.ID != service.user.ID || body.Organization.ID != service.org.ID {
		t.Errorf("response ids do not match the created user and organization")
	}
	if body.Organization.Role != RoleOwner {
		t.Errorf("role = %q, want %q", body.Organization.Role, RoleOwner)
	}
	if strings.Contains(rec.Body.String(), "password") {
		t.Error("response body mentions a password, want it never returned")
	}
}

func TestRegisterErrors(t *testing.T) {
	validBody := `{"email":"a@example.com","password":"a-strong-password","organization_name":"Org"}`

	tests := []struct {
		name        string
		serviceErr  error
		contentType string
		body        string
		wantStatus  int
		wantCode    string
	}{
		{name: "wrong content type", contentType: "text/plain", body: validBody, wantStatus: http.StatusUnsupportedMediaType, wantCode: "invalid_request"},
		{name: "malformed json", contentType: "application/json", body: `{"email":`, wantStatus: http.StatusBadRequest, wantCode: "invalid_request"},
		{name: "unknown field", contentType: "application/json", body: `{"email":"a@example.com","admin":true}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_request"},
		{name: "two json objects", contentType: "application/json", body: validBody + validBody, wantStatus: http.StatusBadRequest, wantCode: "invalid_request"},
		{name: "body too large", contentType: "application/json", body: `{"email":"` + strings.Repeat("a", 2<<20) + `"}`, wantStatus: http.StatusRequestEntityTooLarge, wantCode: "invalid_request"},
		{name: "validation error", serviceErr: &ValidationError{Field: "email", Message: "is required"}, contentType: "application/json", body: validBody, wantStatus: http.StatusBadRequest, wantCode: "validation_failed"},
		{name: "email taken", serviceErr: ErrEmailTaken, contentType: "application/json", body: validBody, wantStatus: http.StatusConflict, wantCode: "email_taken"},
		{name: "unexpected error", serviceErr: errors.New("database exploded"), contentType: "application/json", body: validBody, wantStatus: http.StatusInternalServerError, wantCode: "internal_error"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler := newTestHandler(&fakeService{err: tc.serviceErr})

			rec := postRegister(t, handler, tc.contentType, tc.body)

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if code := errorCode(t, rec); code != tc.wantCode {
				t.Errorf("error code = %q, want %q", code, tc.wantCode)
			}
		})
	}
}

func TestRegisterHidesInternalErrorDetails(t *testing.T) {
	handler := newTestHandler(&fakeService{err: errors.New("pq: connection to 10.0.0.5 refused")})

	rec := postRegister(t, handler, "application/json",
		`{"email":"a@example.com","password":"a-strong-password","organization_name":"Org"}`)

	if strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Errorf("response leaks internal error details: %s", rec.Body.String())
	}
}
