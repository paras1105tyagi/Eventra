package auth

import (
	"net/http"

	"github.com/paras1105tyagi/eventra/backend/internal/httpjson"
)

func RequirePlatformAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := UserFromContext(r.Context())
		if !ok || !user.IsPlatformAdmin {
			httpjson.Error(w, http.StatusNotFound, "not_found", "not found")
			return
		}
		next.ServeHTTP(w, r)
	})
}
