package auth

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
)

const (
	RoleOwner  = "owner"
	RoleMember = "member"

	minPasswordLength = 8
	maxPasswordBytes  = 128
	maxEmailLength    = 254
	maxOrgNameLength  = 100
)

var ErrEmailTaken = errors.New("email is already registered")

type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Field + ": " + e.Message
}

type User struct {
	ID              uuid.UUID
	Email           string
	IsPlatformAdmin bool
	CreatedAt       time.Time
}

type Organization struct {
	ID        uuid.UUID
	Name      string
	CreatedAt time.Time
}

type RegisterInput struct {
	Email            string
	Password         string
	OrganizationName string
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) Register(ctx context.Context, in RegisterInput) (User, Organization, error) {
	email := strings.TrimSpace(in.Email)
	orgName := strings.TrimSpace(in.OrganizationName)

	if err := validateEmail(email); err != nil {
		return User{}, Organization{}, err
	}
	if err := validatePassword(in.Password); err != nil {
		return User{}, Organization{}, err
	}
	if err := validateOrganizationName(orgName); err != nil {
		return User{}, Organization{}, err
	}

	passwordHash, err := HashPassword(in.Password)
	if err != nil {
		return User{}, Organization{}, fmt.Errorf("hash password: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, Organization{}, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	queries := db.New(tx)

	userRow, err := queries.CreateUser(ctx, db.CreateUserParams{Email: email, PasswordHash: passwordHash})
	if err != nil {
		if isUniqueViolation(err, "users_email_key") {
			return User{}, Organization{}, ErrEmailTaken
		}
		return User{}, Organization{}, fmt.Errorf("create user: %w", err)
	}

	orgRow, err := queries.CreateOrganization(ctx, orgName)
	if err != nil {
		return User{}, Organization{}, fmt.Errorf("create organization: %w", err)
	}

	err = queries.AddOrganizationMember(ctx, db.AddOrganizationMemberParams{
		OrganizationID: orgRow.ID,
		UserID:         userRow.ID,
		Role:           RoleOwner,
	})
	if err != nil {
		return User{}, Organization{}, fmt.Errorf("add organization owner: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return User{}, Organization{}, fmt.Errorf("commit transaction: %w", err)
	}

	user := User{ID: userRow.ID, Email: userRow.Email, CreatedAt: userRow.CreatedAt}
	org := Organization{ID: orgRow.ID, Name: orgRow.Name, CreatedAt: orgRow.CreatedAt}
	return user, org, nil
}

func validateEmail(email string) error {
	if email == "" {
		return &ValidationError{Field: "email", Message: "is required"}
	}
	if len(email) > maxEmailLength {
		return &ValidationError{Field: "email", Message: "is too long"}
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return &ValidationError{Field: "email", Message: "is not a valid email address"}
	}
	return nil
}

func validatePassword(password string) error {
	if utf8.RuneCountInString(password) < minPasswordLength {
		return &ValidationError{Field: "password", Message: fmt.Sprintf("must be at least %d characters", minPasswordLength)}
	}
	if len(password) > maxPasswordBytes {
		return &ValidationError{Field: "password", Message: "is too long"}
	}
	return nil
}

func validateOrganizationName(name string) error {
	if name == "" {
		return &ValidationError{Field: "organization_name", Message: "is required"}
	}
	if utf8.RuneCountInString(name) > maxOrgNameLength {
		return &ValidationError{Field: "organization_name", Message: fmt.Sprintf("must be at most %d characters", maxOrgNameLength)}
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return &ValidationError{Field: "organization_name", Message: "must not contain control characters"}
	}
	return nil
}

func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}
