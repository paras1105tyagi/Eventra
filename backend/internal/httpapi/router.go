package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func NewRouter(logger *slog.Logger, db Pinger, authRoutes, orgRoutes http.Handler) http.Handler {
	router := chi.NewRouter()

	router.Use(middleware.RequestID)
	router.Use(requestLogger(logger))
	router.Use(middleware.Recoverer)

	router.Get("/healthz", handleHealthz)
	router.Get("/readyz", handleReadyz(logger, db))

	router.Route("/api/v1", func(r chi.Router) {
		r.Mount("/auth", authRoutes)
		r.Mount("/orgs/{orgID}", orgRoutes)
	})

	return router
}
