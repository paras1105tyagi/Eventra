-- name: CreateOrganization :one
INSERT INTO organizations (name)
VALUES ($1)
RETURNING id, name, created_at;

-- name: AddOrganizationMember :exec
INSERT INTO organization_members (organization_id, user_id, role)
VALUES ($1, $2, $3);

-- name: ListUserOrganizations :many
SELECT o.id, o.name, o.created_at, m.role
FROM organization_members m
JOIN organizations o ON o.id = m.organization_id
WHERE m.user_id = $1
ORDER BY o.created_at, o.id;

-- name: GetMembership :one
SELECT o.id, o.name, o.created_at, m.role
FROM organization_members m
JOIN organizations o ON o.id = m.organization_id
WHERE m.organization_id = $1
  AND m.user_id = $2;

-- name: RenameOrganization :one
UPDATE organizations
SET name = $2,
    updated_at = now()
WHERE id = $1
RETURNING id, name, created_at;

-- name: ListOrganizationMembers :many
SELECT u.id, u.email, m.role, m.created_at
FROM organization_members m
JOIN users u ON u.id = m.user_id
WHERE m.organization_id = $1
ORDER BY m.created_at, u.email;
