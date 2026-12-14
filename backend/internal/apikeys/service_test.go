package apikeys

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/testutil"
)

func createOrg(t *testing.T, pool *pgxpool.Pool, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(context.Background(), `INSERT INTO organizations (name) VALUES ($1) RETURNING id`, name).Scan(&id); err != nil {
		t.Fatalf("create organization: %v", err)
	}
	return id
}

func TestServiceAPIKeys(t *testing.T) {
	pool := testutil.NewPostgres(t)
	service := NewService(pool)
	ctx := context.Background()

	orgA := createOrg(t, pool, "Org A")
	orgB := createOrg(t, pool, "Org B")

	t.Run("create returns the secret once and stores only its hash", func(t *testing.T) {
		created, err := service.Create(ctx, orgA, "  Production  ")
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}
		if !strings.HasPrefix(created.Secret, "eventra_") {
			t.Errorf("secret = %q, want eventra_ prefix", created.Secret)
		}
		if created.Name != "Production" {
			t.Errorf("name = %q, want trimmed %q", created.Name, "Production")
		}
		if !strings.HasPrefix(created.Secret, created.Prefix) || len(created.Prefix) >= len(created.Secret) {
			t.Errorf("prefix %q is not a short leading part of the secret", created.Prefix)
		}

		var stored []byte
		if err := pool.QueryRow(ctx, `SELECT key_hash FROM api_keys WHERE id = $1`, created.ID).Scan(&stored); err != nil {
			t.Fatalf("query key: %v", err)
		}
		if !bytes.Equal(stored, HashKey(created.Secret)) {
			t.Error("stored hash does not match the secret's hash")
		}
		if bytes.Contains(stored, []byte(created.Secret)) {
			t.Error("raw secret stored in the database")
		}
	})

	t.Run("two keys never share a secret", func(t *testing.T) {
		first, err := service.Create(ctx, orgA, "one")
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}
		second, err := service.Create(ctx, orgA, "two")
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}
		if first.Secret == second.Secret {
			t.Error("two keys have the same secret")
		}
	})

	t.Run("rejects invalid names", func(t *testing.T) {
		for _, name := range []string{"", "   ", strings.Repeat("n", 101), "pr\x00od", "line\nbreak"} {
			if _, err := service.Create(ctx, orgA, name); !errors.Is(err, ErrInvalidName) {
				t.Errorf("Create(%q) error = %v, want ErrInvalidName", name, err)
			}
		}
	})

	t.Run("list only returns the organization's own keys", func(t *testing.T) {
		keyB, err := service.Create(ctx, orgB, "Org B key")
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}

		keysA, err := service.List(ctx, orgA)
		if err != nil {
			t.Fatalf("List() returned error: %v", err)
		}
		for _, key := range keysA {
			if key.ID == keyB.ID {
				t.Fatal("org A's list contains org B's key")
			}
		}

		keysB, err := service.List(ctx, orgB)
		if err != nil {
			t.Fatalf("List() returned error: %v", err)
		}
		if len(keysB) != 1 || keysB[0].ID != keyB.ID {
			t.Errorf("org B keys = %+v, want only its own key", keysB)
		}
	})

	t.Run("an organization cannot revoke another organization's key", func(t *testing.T) {
		keyB, err := service.Create(ctx, orgB, "protected")
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}

		if err := service.Revoke(ctx, orgA, keyB.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("cross-org Revoke() error = %v, want ErrNotFound", err)
		}

		var revoked bool
		if err := pool.QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM api_keys WHERE id = $1`, keyB.ID).Scan(&revoked); err != nil {
			t.Fatalf("query key: %v", err)
		}
		if revoked {
			t.Error("org A revoked org B's key")
		}
	})

	t.Run("revoke marks the key revoked and is idempotent", func(t *testing.T) {
		key, err := service.Create(ctx, orgA, "to revoke")
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}
		if err := service.Revoke(ctx, orgA, key.ID); err != nil {
			t.Fatalf("Revoke() returned error: %v", err)
		}
		if err := service.Revoke(ctx, orgA, key.ID); err != nil {
			t.Fatalf("second Revoke() returned error: %v", err)
		}

		keys, err := service.List(ctx, orgA)
		if err != nil {
			t.Fatalf("List() returned error: %v", err)
		}
		for _, k := range keys {
			if k.ID == key.ID && k.RevokedAt == nil {
				t.Error("revoked key has no revoked_at")
			}
		}
	})

	t.Run("revoking an unknown key returns not found", func(t *testing.T) {
		if err := service.Revoke(ctx, orgA, uuid.New()); !errors.Is(err, ErrNotFound) {
			t.Errorf("error = %v, want ErrNotFound", err)
		}
	})

	t.Run("authenticate accepts active keys and rejects revoked or unknown ones", func(t *testing.T) {
		created, err := service.Create(ctx, orgA, "ingest")
		if err != nil {
			t.Fatalf("Create() returned error: %v", err)
		}

		principal, err := service.Authenticate(ctx, created.Secret)
		if err != nil {
			t.Fatalf("Authenticate() returned error: %v", err)
		}
		if principal.OrganizationID != orgA || principal.KeyID != created.ID {
			t.Errorf("principal = %+v, want org %v key %v", principal, orgA, created.ID)
		}

		for _, key := range []string{"eventra_unknown", "not-an-eventra-key", ""} {
			if _, err := service.Authenticate(ctx, key); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("Authenticate(%q) error = %v, want ErrInvalidKey", key, err)
			}
		}

		if err := service.Revoke(ctx, orgA, created.ID); err != nil {
			t.Fatalf("Revoke() returned error: %v", err)
		}
		if _, err := service.Authenticate(ctx, created.Secret); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("Authenticate() after revoke error = %v, want ErrInvalidKey", err)
		}
	})
}
