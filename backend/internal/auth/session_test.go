package auth

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/paras1105tyagi/eventra/backend/internal/testutil"
)

func TestServiceSessions(t *testing.T) {
	pool := testutil.NewPostgres(t)
	service := NewService(pool)
	ctx := context.Background()

	registered, org, err := service.Register(ctx, RegisterInput{
		Email:            "owner@acme.com",
		Password:         "a-strong-password",
		OrganizationName: "Acme",
	})
	if err != nil {
		t.Fatalf("Register() returned error: %v", err)
	}

	t.Run("login with correct password creates a usable session", func(t *testing.T) {
		user, session, err := service.Login(ctx, "OWNER@acme.com", "a-strong-password")
		if err != nil {
			t.Fatalf("Login() returned error: %v", err)
		}
		if user.ID != registered.ID {
			t.Errorf("user id = %v, want %v", user.ID, registered.ID)
		}

		authed, err := service.Authenticate(ctx, session.Token)
		if err != nil {
			t.Fatalf("Authenticate() returned error: %v", err)
		}
		if authed.ID != registered.ID {
			t.Errorf("authenticated user = %v, want %v", authed.ID, registered.ID)
		}
	})

	t.Run("session token is stored only as a hash", func(t *testing.T) {
		_, session, err := service.Login(ctx, "owner@acme.com", "a-strong-password")
		if err != nil {
			t.Fatalf("Login() returned error: %v", err)
		}

		var stored []byte
		err = pool.QueryRow(ctx, `SELECT token_hash FROM sessions WHERE token_hash = $1`, hashSessionToken(session.Token)).Scan(&stored)
		if err != nil {
			t.Fatalf("query session: %v", err)
		}
		if bytes.Equal(stored, []byte(session.Token)) {
			t.Error("raw session token stored in the database")
		}
	})

	t.Run("wrong password and unknown email are indistinguishable", func(t *testing.T) {
		_, _, errWrong := service.Login(ctx, "owner@acme.com", "wrong-password")
		_, _, errUnknown := service.Login(ctx, "nobody@acme.com", "a-strong-password")
		_, _, errNUL := service.Login(ctx, "owner\x00@acme.com", "a-strong-password")

		if !errors.Is(errWrong, ErrInvalidCredentials) || !errors.Is(errUnknown, ErrInvalidCredentials) || !errors.Is(errNUL, ErrInvalidCredentials) {
			t.Errorf("errors = (%v, %v, %v), want ErrInvalidCredentials for all", errWrong, errUnknown, errNUL)
		}
	})

	t.Run("logout revokes the session", func(t *testing.T) {
		_, session, err := service.Login(ctx, "owner@acme.com", "a-strong-password")
		if err != nil {
			t.Fatalf("Login() returned error: %v", err)
		}
		if err := service.Logout(ctx, session.Token); err != nil {
			t.Fatalf("Logout() returned error: %v", err)
		}
		if _, err := service.Authenticate(ctx, session.Token); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("Authenticate() after logout error = %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("expired session is rejected", func(t *testing.T) {
		_, session, err := service.Login(ctx, "owner@acme.com", "a-strong-password")
		if err != nil {
			t.Fatalf("Login() returned error: %v", err)
		}
		_, err = pool.Exec(ctx, `UPDATE sessions SET expires_at = now() - interval '1 second' WHERE token_hash = $1`, hashSessionToken(session.Token))
		if err != nil {
			t.Fatalf("expire session: %v", err)
		}
		if _, err := service.Authenticate(ctx, session.Token); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("Authenticate() with expired session error = %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("unknown token is rejected", func(t *testing.T) {
		if _, err := service.Authenticate(ctx, "made-up-token"); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("error = %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("lists the user's organizations with role", func(t *testing.T) {
		memberships, err := service.ListOrganizations(ctx, registered.ID)
		if err != nil {
			t.Fatalf("ListOrganizations() returned error: %v", err)
		}
		if len(memberships) != 1 || memberships[0].Organization.ID != org.ID || memberships[0].Role != RoleOwner {
			t.Errorf("memberships = %+v, want one owner membership of %v", memberships, org.ID)
		}
	})
}
