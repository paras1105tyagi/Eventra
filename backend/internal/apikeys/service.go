package apikeys

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
)

const (
	keyPrefix        = "eventra_"
	secretBytes      = 32
	displayPrefixLen = len(keyPrefix) + 8
	maxNameLength    = 100
)

var (
	ErrNotFound    = errors.New("api key not found")
	ErrInvalidName = errors.New("name must be 1-100 characters with no control characters")
)

type APIKey struct {
	ID        uuid.UUID
	Name      string
	Prefix    string
	CreatedAt time.Time
	RevokedAt *time.Time
}

type CreatedKey struct {
	APIKey
	Secret string
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) Create(ctx context.Context, orgID uuid.UUID, name string) (CreatedKey, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxNameLength || strings.ContainsFunc(name, unicode.IsControl) {
		return CreatedKey{}, ErrInvalidName
	}

	secret, err := generateKey()
	if err != nil {
		return CreatedKey{}, err
	}

	row, err := db.New(s.pool).CreateAPIKey(ctx, db.CreateAPIKeyParams{
		OrganizationID: orgID,
		Name:           name,
		Prefix:         secret[:displayPrefixLen],
		KeyHash:        HashKey(secret),
	})
	if err != nil {
		return CreatedKey{}, fmt.Errorf("create api key: %w", err)
	}

	return CreatedKey{
		APIKey: APIKey{ID: row.ID, Name: row.Name, Prefix: row.Prefix, CreatedAt: row.CreatedAt},
		Secret: secret,
	}, nil
}

func (s *Service) List(ctx context.Context, orgID uuid.UUID) ([]APIKey, error) {
	rows, err := db.New(s.pool).ListAPIKeys(ctx, orgID)
	if err != nil {
		return nil, fmt.Errorf("list api keys: %w", err)
	}

	keys := make([]APIKey, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, APIKey{
			ID:        row.ID,
			Name:      row.Name,
			Prefix:    row.Prefix,
			CreatedAt: row.CreatedAt,
			RevokedAt: row.RevokedAt,
		})
	}
	return keys, nil
}

func (s *Service) Revoke(ctx context.Context, orgID, keyID uuid.UUID) error {
	affected, err := db.New(s.pool).RevokeAPIKey(ctx, db.RevokeAPIKeyParams{ID: keyID, OrganizationID: orgID})
	if err != nil {
		return fmt.Errorf("revoke api key: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func HashKey(key string) []byte {
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}

func generateKey() (string, error) {
	b := make([]byte, secretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate api key: %w", err)
	}
	return keyPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}
