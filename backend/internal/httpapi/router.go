package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type Routes struct {
	Auth   http.Handler
	Orgs   http.Handler
	Events http.Handler
	Admin  http.Handler
}

func NewRouter(logger *slog.Logger, db Pinger, routes Routes) http.Handler {
	router := chi.NewRouter()

	router.Use(middleware.RequestID)
	router.Use(requestLogger(logger))
	router.Use(middleware.Recoverer)

	router.Get("/healthz", handleHealthz)
	router.Get("/readyz", handleReadyz(logger, db))

	router.Route("/api/v1", func(r chi.Router) {
		r.Mount("/auth", routes.Auth)
		r.Mount("/orgs/{orgID}", routes.Orgs)
		r.Mount("/events", routes.Events)
		r.Mount("/admin", routes.Admin)
	})

	return router
}
