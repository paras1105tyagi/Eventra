package organizations

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/paras1105tyagi/eventra/backend/internal/testutil"
)

func TestService(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx := context.Background()
	service := NewService(pool)
	acme := testutil.NewTenant(t, pool, "Acme")
	globex := testutil.NewTenant(t, pool, "Globex")

	t.Run("renames only the given organization", func(t *testing.T) {
		org, err := service.Rename(ctx, acme.OrgID, "  Acme Retail  ")
		if err != nil {
			t.Fatalf("Rename() returned error: %v", err)
		}
		if org.Name != "Acme Retail" || org.ID != acme.OrgID {
			t.Errorf("org = %+v, want trimmed new name", org)
		}
		var other string
		if err := pool.QueryRow(ctx, `SELECT name FROM organizations WHERE id = $1`, globex.OrgID).Scan(&other); err != nil || other != "Globex" {
			t.Errorf("other organization name = %q, %v; want unchanged", other, err)
		}
	})

	t.Run("rejects invalid names", func(t *testing.T) {
		for _, name := range []string{"", "   ", strings.Repeat("a", 101), "bad\x00name", "tab\tname"} {
			if _, err := service.Rename(ctx, acme.OrgID, name); !errors.Is(err, ErrInvalidName) {
				t.Errorf("Rename(%q) error = %v, want ErrInvalidName", name, err)
			}
		}
		if _, err := service.Rename(ctx, acme.OrgID, strings.Repeat("é", 100)); err != nil {
			t.Errorf("100 multi-byte characters rejected: %v", err)
		}
	})

	t.Run("unknown organization", func(t *testing.T) {
		if _, err := service.Rename(ctx, uuid.New(), "Ghost"); !errors.Is(err, ErrNotFound) {
			t.Errorf("error = %v, want ErrNotFound", err)
		}
	})

	t.Run("lists only this organization's members", func(t *testing.T) {
		members, err := service.Members(ctx, acme.OrgID)
		if err != nil {
			t.Fatalf("Members() returned error: %v", err)
		}
		if len(members) != 1 || members[0].UserID != acme.UserID || members[0].Role != "owner" {
			t.Errorf("members = %+v, want only Acme's owner", members)
		}
	})
}
