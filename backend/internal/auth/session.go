package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
)

const (
	SessionTTL         = 7 * 24 * time.Hour
	sessionTokenLength = 32
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrUnauthenticated    = errors.New("not authenticated")
)

var dummyPasswordHash = mustHashPassword("eventra-timing-equalizer")

type Membership struct {
	Organization Organization
	Role         string
}

type Session struct {
	Token     string
	ExpiresAt time.Time
}

func (s *Service) Login(ctx context.Context, email, password string) (User, Session, error) {
	email = strings.TrimSpace(email)
	if email == "" || password == "" || len(password) > maxPasswordBytes || strings.ContainsRune(email, 0) {
		return User{}, Session{}, ErrInvalidCredentials
	}

	queries := db.New(s.pool)

	row, err := queries.GetUserByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		_, _ = VerifyPassword(password, dummyPasswordHash)
		return User{}, Session{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, Session{}, fmt.Errorf("get user by email: %w", err)
	}

	ok, err := VerifyPassword(password, row.PasswordHash)
	if err != nil {
		return User{}, Session{}, fmt.Errorf("verify password: %w", err)
	}
	if !ok {
		return User{}, Session{}, ErrInvalidCredentials
	}

	token, err := newSessionToken()
	if err != nil {
		return User{}, Session{}, err
	}
	expiresAt := time.Now().Add(SessionTTL)

	err = queries.CreateSession(ctx, db.CreateSessionParams{
		TokenHash: hashSessionToken(token),
		UserID:    row.ID,
		ExpiresAt: expiresAt,
	})
	if err != nil {
		return User{}, Session{}, fmt.Errorf("create session: %w", err)
	}

	user := User{ID: row.ID, Email: row.Email, IsPlatformAdmin: row.IsPlatformAdmin, CreatedAt: row.CreatedAt}
	return user, Session{Token: token, ExpiresAt: expiresAt}, nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	if token == "" {
		return User{}, ErrUnauthenticated
	}

	row, err := db.New(s.pool).GetSessionUser(ctx, hashSessionToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUnauthenticated
	}
	if err != nil {
		return User{}, fmt.Errorf("get session user: %w", err)
	}

	return User{ID: row.ID, Email: row.Email, IsPlatformAdmin: row.IsPlatformAdmin, CreatedAt: row.CreatedAt}, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	if err := db.New(s.pool).DeleteSession(ctx, hashSessionToken(token)); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func (s *Service) ListOrganizations(ctx context.Context, userID uuid.UUID) ([]Membership, error) {
	rows, err := db.New(s.pool).ListUserOrganizations(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list user organizations: %w", err)
	}

	memberships := make([]Membership, 0, len(rows))
	for _, row := range rows {
		memberships = append(memberships, Membership{
			Organization: Organization{ID: row.ID, Name: row.Name, CreatedAt: row.CreatedAt},
			Role:         row.Role,
		})
	}
	return memberships, nil
}

func newSessionToken() (string, error) {
	b := make([]byte, sessionTokenLength)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate session token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashSessionToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func mustHashPassword(password string) string {
	hash, err := HashPassword(password)
	if err != nil {
		panic(fmt.Sprintf("hash dummy password: %v", err))
	}
	return hash
}
