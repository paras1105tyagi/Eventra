package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/redis/go-redis/v9"

	"github.com/paras1105tyagi/eventra/backend/internal/actions"
	"github.com/paras1105tyagi/eventra/backend/internal/apikeys"
	"github.com/paras1105tyagi/eventra/backend/internal/auth"
	"github.com/paras1105tyagi/eventra/backend/internal/config"
	"github.com/paras1105tyagi/eventra/backend/internal/database"
	"github.com/paras1105tyagi/eventra/backend/internal/events"
	"github.com/paras1105tyagi/eventra/backend/internal/executions"
	"github.com/paras1105tyagi/eventra/backend/internal/httpapi"
	"github.com/paras1105tyagi/eventra/backend/internal/metrics"
	"github.com/paras1105tyagi/eventra/backend/internal/organizations"
	"github.com/paras1105tyagi/eventra/backend/internal/ratelimit"
	"github.com/paras1105tyagi/eventra/backend/internal/stats"
	"github.com/paras1105tyagi/eventra/backend/internal/workflows"
)

func main() {
	cfg, err := config.LoadAPI()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		os.Exit(1)
	}

	logger := newLogger(cfg.Config)

	pool, err := database.NewPool(context.Background(), cfg.DatabaseURL)
	if err != nil {
		logger.Error("database connection failed", "error", err)
		os.Exit(1)
	}
	defer pool.Close()
	logger.Info("connected to database")

	redisOptions, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		logger.Error("invalid REDIS_URL", "error", err)
		os.Exit(1)
	}
	redisClient := redis.NewClient(redisOptions)
	defer redisClient.Close()
	rule := ratelimit.Rule{PerSecond: cfg.EventRatePerSecond, Burst: cfg.EventRateBurst}
	eventLimiter := ratelimit.NewFallback(ratelimit.NewRedis(redisClient, rule), ratelimit.NewMemory(rule), logger)
	limitByOrg := func(r *http.Request) (string, bool) {
		principal, ok := apikeys.PrincipalFromContext(r.Context())
		return "events:" + principal.OrganizationID.String(), ok
	}

	authHandler := auth.NewHandler(auth.NewService(pool), logger, cfg.IsProduction())
	apiKeyService := apikeys.NewService(pool)
	apiKeyHandler := apikeys.NewHandler(apiKeyService, logger)
	eventHandler := events.NewHandler(events.NewService(pool), logger)
	workflowHandler := workflows.NewHandler(workflows.NewService(pool, actions.DefaultRegistry()), logger)
	executionHandler := executions.NewHandler(executions.NewService(pool), logger)
	statsHandler := stats.NewHandler(stats.NewService(pool), logger)
	orgHandler := organizations.NewHandler(organizations.NewService(pool), logger)

	orgRoutes := chi.NewRouter()
	orgRoutes.Use(authHandler.RequireSession, authHandler.RequireOrganizationMember)
	orgRoutes.Mount("/api-keys", apiKeyHandler.Routes())
	orgRoutes.Mount("/events", eventHandler.OrgRoutes())
	orgRoutes.Mount("/workflows", workflowHandler.Routes())
	orgRoutes.Mount("/executions", executionHandler.Routes())
	orgRoutes.Mount("/stats", statsHandler.OrgRoutes())
	orgRoutes.Get("/members", orgHandler.ListMembers)
	orgRoutes.With(auth.RequireOwner).Patch("/", orgHandler.Rename)

	adminRoutes := chi.NewRouter()
	adminRoutes.Use(authHandler.RequireSession, auth.RequirePlatformAdmin)
	adminRoutes.Mount("/", statsHandler.AdminRoutes())

	routes := httpapi.Routes{
		Auth:   authHandler.Routes(),
		Orgs:   orgRoutes,
		Events: apikeys.RequireAPIKey(apiKeyService, logger)(ratelimit.Middleware(eventLimiter, logger, limitByOrg)(eventHandler.IngestRoutes())),
		Admin:  adminRoutes,
	}

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.NewRouter(logger, pool, routes),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go metrics.Serve(ctx, cfg.MetricsAddr, logger)

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("Eventra API listening", "addr", cfg.HTTPAddr, "env", cfg.AppEnv, "event_rate_per_second", cfg.EventRatePerSecond, "event_rate_burst", cfg.EventRateBurst)
		serverErr <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErr:
		logger.Error("Eventra server stopped", "error", err)
		os.Exit(1)
	case <-ctx.Done():
		logger.Info("shutdown signal received, finishing in-flight requests")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}

	logger.Info("Eventra API stopped cleanly")
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}

	if cfg.IsProduction() {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}
