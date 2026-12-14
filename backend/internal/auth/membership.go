package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
	"github.com/paras1105tyagi/eventra/backend/internal/httpjson"
)

var ErrNotMember = errors.New("user is not a member of this organization")

type membershipContextKey struct{}

func (s *Service) GetMembership(ctx context.Context, orgID, userID uuid.UUID) (Membership, error) {
	row, err := db.New(s.pool).GetMembership(ctx, db.GetMembershipParams{OrganizationID: orgID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Membership{}, ErrNotMember
	}
	if err != nil {
		return Membership{}, fmt.Errorf("get membership: %w", err)
	}

	return Membership{
		Organization: Organization{ID: row.ID, Name: row.Name, CreatedAt: row.CreatedAt},
		Role:         row.Role,
	}, nil
}

func MembershipFromContext(ctx context.Context) (Membership, bool) {
	membership, ok := ctx.Value(membershipContextKey{}).(Membership)
	return membership, ok
}

func (h *Handler) RequireOrganizationMember(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := UserFromContext(r.Context())
		if !ok {
			httpjson.Error(w, http.StatusUnauthorized, "unauthenticated", "you must be logged in")
			return
		}

		orgID, err := uuid.Parse(chi.URLParam(r, "orgID"))
		if err != nil {
			httpjson.Error(w, http.StatusNotFound, "not_found", "organization not found")
			return
		}

		membership, err := h.service.GetMembership(r.Context(), orgID, user.ID)
		if errors.Is(err, ErrNotMember) {
			httpjson.Error(w, http.StatusNotFound, "not_found", "organization not found")
			return
		}
		if err != nil {
			h.internalError(w, "get membership failed", err)
			return
		}

		next.ServeHTTP(w, r.WithContext(ContextWithMembership(r.Context(), membership)))
	})
}

func ContextWithMembership(ctx context.Context, membership Membership) context.Context {
	return context.WithValue(ctx, membershipContextKey{}, membership)
}

func RequireOwner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		membership, ok := MembershipFromContext(r.Context())
		if !ok || membership.Role != RoleOwner {
			httpjson.Error(w, http.StatusForbidden, "forbidden", "only organization owners can do this")
			return
		}
		next.ServeHTTP(w, r)
	})
}
