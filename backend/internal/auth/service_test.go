package auth

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/paras1105tyagi/eventra/backend/internal/testutil"
)

func TestServiceRegister(t *testing.T) {
	pool := testutil.NewPostgres(t)
	service := NewService(pool)
	ctx := context.Background()

	t.Run("creates user, organization and owner membership", func(t *testing.T) {
		user, org, err := service.Register(ctx, RegisterInput{
			Email:            "  Owner@Acme.com ",
			Password:         "a-strong-password",
			OrganizationName: " Acme Corp ",
		})
		if err != nil {
			t.Fatalf("Register() returned error: %v", err)
		}

		if user.Email != "Owner@Acme.com" {
			t.Errorf("user email = %q, want trimmed %q", user.Email, "Owner@Acme.com")
		}
		if org.Name != "Acme Corp" {
			t.Errorf("organization name = %q, want trimmed %q", org.Name, "Acme Corp")
		}

		var role, passwordHash string
		err = pool.QueryRow(ctx,
			`SELECT m.role, u.password_hash
			   FROM organization_members m
			   JOIN users u ON u.id = m.user_id
			  WHERE m.user_id = $1 AND m.organization_id = $2`,
			user.ID, org.ID,
		).Scan(&role, &passwordHash)
		if err != nil {
			t.Fatalf("query membership: %v", err)
		}
		if role != RoleOwner {
			t.Errorf("role = %q, want %q", role, RoleOwner)
		}
		if !strings.HasPrefix(passwordHash, "$argon2id$") {
			t.Errorf("stored password is not an argon2id hash: %q", passwordHash)
		}

		ok, err := VerifyPassword("a-strong-password", passwordHash)
		if err != nil || !ok {
			t.Errorf("stored hash does not verify the original password (ok=%v, err=%v)", ok, err)
		}
	})

	t.Run("rejects duplicate email regardless of case and creates nothing", func(t *testing.T) {
		_, _, err := service.Register(ctx, RegisterInput{
			Email:            "dup@example.com",
			Password:         "a-strong-password",
			OrganizationName: "First",
		})
		if err != nil {
			t.Fatalf("first Register() returned error: %v", err)
		}

		var orgsBefore int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM organizations`).Scan(&orgsBefore); err != nil {
			t.Fatalf("count organizations: %v", err)
		}

		_, _, err = service.Register(ctx, RegisterInput{
			Email:            "DUP@Example.com",
			Password:         "another-password",
			OrganizationName: "Second",
		})
		if !errors.Is(err, ErrEmailTaken) {
			t.Fatalf("error = %v, want ErrEmailTaken", err)
		}

		var orgsAfter int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM organizations`).Scan(&orgsAfter); err != nil {
			t.Fatalf("count organizations: %v", err)
		}
		if orgsAfter != orgsBefore {
			t.Errorf("organizations count changed from %d to %d, want the failed registration to roll back", orgsBefore, orgsAfter)
		}
	})

	t.Run("rejects invalid input", func(t *testing.T) {
		tests := []struct {
			name  string
			input RegisterInput
			field string
		}{
			{name: "missing email", input: RegisterInput{Email: "", Password: "a-strong-password", OrganizationName: "Org"}, field: "email"},
			{name: "malformed email", input: RegisterInput{Email: "not-an-email", Password: "a-strong-password", OrganizationName: "Org"}, field: "email"},
			{name: "email with display name", input: RegisterInput{Email: "Paras <p@example.com>", Password: "a-strong-password", OrganizationName: "Org"}, field: "email"},
			{name: "short password", input: RegisterInput{Email: "a@example.com", Password: "short", OrganizationName: "Org"}, field: "password"},
			{name: "long password", input: RegisterInput{Email: "a@example.com", Password: strings.Repeat("x", 129), OrganizationName: "Org"}, field: "password"},
			{name: "blank organization", input: RegisterInput{Email: "a@example.com", Password: "a-strong-password", OrganizationName: "   "}, field: "organization_name"},
			{name: "long organization", input: RegisterInput{Email: "a@example.com", Password: "a-strong-password", OrganizationName: strings.Repeat("o", 101)}, field: "organization_name"},
			{name: "organization with NUL", input: RegisterInput{Email: "a@example.com", Password: "a-strong-password", OrganizationName: "Ac\x00me"}, field: "organization_name"},
			{name: "organization with newline", input: RegisterInput{Email: "a@example.com", Password: "a-strong-password", OrganizationName: "Ac\nme"}, field: "organization_name"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, _, err := service.Register(ctx, tc.input)
				var validationErr *ValidationError
				if !errors.As(err, &validationErr) {
					t.Fatalf("error = %v, want *ValidationError", err)
				}
				if validationErr.Field != tc.field {
					t.Errorf("field = %q, want %q", validationErr.Field, tc.field)
				}
			})
		}
	})
}
