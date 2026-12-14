package testutil

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Tenant struct {
	OrgID  uuid.UUID
	UserID uuid.UUID
	KeyID  uuid.UUID
}

func NewTenant(t *testing.T, pool *pgxpool.Pool, name string) Tenant {
	t.Helper()
	ctx := context.Background()

	var tenant Tenant
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ($1) RETURNING id`, name).Scan(&tenant.OrgID); err != nil {
		t.Fatalf("create organization: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ($1, 'x') RETURNING id`, uuid.NewString()+"@example.com").Scan(&tenant.UserID); err != nil {
		t.Fatalf("create user: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO organization_members (organization_id, user_id, role) VALUES ($1, $2, 'owner')`, tenant.OrgID, tenant.UserID); err != nil {
		t.Fatalf("create membership: %v", err)
	}
	err := pool.QueryRow(ctx,
		`INSERT INTO api_keys (organization_id, name, prefix, key_hash) VALUES ($1, 'test', 'eventra_test', $2) RETURNING id`,
		tenant.OrgID, []byte(uuid.NewString()),
	).Scan(&tenant.KeyID)
	if err != nil {
		t.Fatalf("create api key: %v", err)
	}
	return tenant
}
