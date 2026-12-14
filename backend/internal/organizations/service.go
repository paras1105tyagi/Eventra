package organizations

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
)

const maxNameLength = 100

var (
	ErrInvalidName = errors.New("name must be 1 to 100 characters without control characters")
	ErrNotFound    = errors.New("organization not found")
)

type Organization struct {
	ID        uuid.UUID
	Name      string
	CreatedAt time.Time
}

type Member struct {
	UserID   uuid.UUID
	Email    string
	Role     string
	JoinedAt time.Time
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) Rename(ctx context.Context, orgID uuid.UUID, name string) (Organization, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxNameLength || strings.ContainsFunc(name, unicode.IsControl) {
		return Organization{}, ErrInvalidName
	}

	row, err := db.New(s.pool).RenameOrganization(ctx, db.RenameOrganizationParams{ID: orgID, Name: name})
	if errors.Is(err, pgx.ErrNoRows) {
		return Organization{}, ErrNotFound
	}
	if err != nil {
		return Organization{}, fmt.Errorf("rename organization: %w", err)
	}
	return Organization{ID: row.ID, Name: row.Name, CreatedAt: row.CreatedAt}, nil
}

func (s *Service) Members(ctx context.Context, orgID uuid.UUID) ([]Member, error) {
	rows, err := db.New(s.pool).ListOrganizationMembers(ctx, orgID)
	if err != nil {
		return nil, fmt.Errorf("list organization members: %w", err)
	}
	members := make([]Member, 0, len(rows))
	for _, row := range rows {
		members = append(members, Member{UserID: row.ID, Email: row.Email, Role: row.Role, JoinedAt: row.CreatedAt})
	}
	return members, nil
}
