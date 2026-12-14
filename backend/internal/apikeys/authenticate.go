package apikeys

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
	"github.com/paras1105tyagi/eventra/backend/internal/httpjson"
)

var ErrInvalidKey = errors.New("invalid api key")

type Principal struct {
	KeyID          uuid.UUID
	OrganizationID uuid.UUID
}

type principalContextKey struct{}

func (s *Service) Authenticate(ctx context.Context, key string) (Principal, error) {
	if !strings.HasPrefix(key, keyPrefix) {
		return Principal{}, ErrInvalidKey
	}

	row, err := db.New(s.pool).GetActiveAPIKeyByHash(ctx, HashKey(key))
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, ErrInvalidKey
	}
	if err != nil {
		return Principal{}, fmt.Errorf("get api key: %w", err)
	}

	return Principal{KeyID: row.ID, OrganizationID: row.OrganizationID}, nil
}

func ContextWithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, principal)
}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalContextKey{}).(Principal)
	return principal, ok
}

type keyAuthenticator interface {
	Authenticate(ctx context.Context, key string) (Principal, error)
}

func RequireAPIKey(authenticator keyAuthenticator, logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key, ok := bearerToken(r)
			if !ok {
				httpjson.Error(w, http.StatusUnauthorized, "invalid_api_key", "missing or invalid api key")
				return
			}

			principal, err := authenticator.Authenticate(r.Context(), key)
			if errors.Is(err, ErrInvalidKey) {
				httpjson.Error(w, http.StatusUnauthorized, "invalid_api_key", "missing or invalid api key")
				return
			}
			if err != nil {
				logger.Error("authenticate api key failed", "error", err)
				httpjson.Error(w, http.StatusInternalServerError, "internal_error", "something went wrong")
				return
			}

			next.ServeHTTP(w, r.WithContext(ContextWithPrincipal(r.Context(), principal)))
		})
	}
}

func bearerToken(r *http.Request) (string, bool) {
	scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}
