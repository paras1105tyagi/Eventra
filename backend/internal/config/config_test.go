package config

import (
	"log/slog"
	"slices"
	"testing"
	"time"
)

const testDatabaseURL = "postgres://user:pass@localhost:5432/db"

func TestLoadDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", testDatabaseURL)
	t.Setenv("APP_ENV", "")
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("LOG_LEVEL", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}

	if cfg.AppEnv != "development" {
		t.Errorf("AppEnv = %q, want %q", cfg.AppEnv, "development")
	}
	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q, want %q", cfg.HTTPAddr, ":8080")
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %v, want %v", cfg.LogLevel, slog.LevelInfo)
	}
}

func TestLoadFromEnvironment(t *testing.T) {
	t.Setenv("DATABASE_URL", testDatabaseURL)
	t.Setenv("APP_ENV", "production")
	t.Setenv("HTTP_ADDR", ":9090")
	t.Setenv("LOG_LEVEL", "debug")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}

	if !cfg.IsProduction() {
		t.Errorf("IsProduction() = false, want true")
	}
	if cfg.HTTPAddr != ":9090" {
		t.Errorf("HTTPAddr = %q, want %q", cfg.HTTPAddr, ":9090")
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Errorf("LogLevel = %v, want %v", cfg.LogLevel, slog.LevelDebug)
	}
	if cfg.DatabaseURL != testDatabaseURL {
		t.Errorf("DatabaseURL = %q, want %q", cfg.DatabaseURL, testDatabaseURL)
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name        string
		databaseURL string
		appEnv      string
		logLevel    string
	}{
		{name: "missing database url", databaseURL: "", appEnv: "development", logLevel: "info"},
		{name: "unknown app env", databaseURL: testDatabaseURL, appEnv: "prod", logLevel: "info"},
		{name: "unknown log level", databaseURL: testDatabaseURL, appEnv: "development", logLevel: "loud"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", tc.databaseURL)
			t.Setenv("APP_ENV", tc.appEnv)
			t.Setenv("LOG_LEVEL", tc.logLevel)

			_, err := Load()
			if err == nil {
				t.Fatal("Load() returned nil error, want an error")
			}
		})
	}
}

func TestLoadWorker(t *testing.T) {
	t.Setenv("DATABASE_URL", testDatabaseURL)
	t.Setenv("RABBITMQ_URL", "amqp://user:pass@localhost:5672/vhost")
	t.Setenv("SMTP_HOST", "")
	t.Setenv("SMTP_PORT", "")
	t.Setenv("EMAIL_FROM", "")
	t.Setenv("EVENT_RETENTION_DAYS", "")
	t.Setenv("WEBHOOK_ALLOWED_HOSTS", "")

	cfg, err := LoadWorker()
	if err != nil {
		t.Fatalf("LoadWorker() returned error: %v", err)
	}
	if cfg.SMTPAddr != "localhost:1025" {
		t.Errorf("SMTPAddr = %q, want localhost:1025", cfg.SMTPAddr)
	}
	if cfg.EmailFrom != "no-reply@eventra.local" {
		t.Errorf("EmailFrom = %q, want the default", cfg.EmailFrom)
	}
	if cfg.DatabaseURL != testDatabaseURL {
		t.Errorf("DatabaseURL = %q, want the base config", cfg.DatabaseURL)
	}
	if cfg.EventRetention != 7*24*time.Hour {
		t.Errorf("EventRetention = %v, want 7 days by default", cfg.EventRetention)
	}

	if cfg.WebhookAllowedHosts != nil {
		t.Errorf("WebhookAllowedHosts = %v, want none by default", cfg.WebhookAllowedHosts)
	}

	t.Setenv("WEBHOOK_ALLOWED_HOSTS", "seed:9090, hooks.internal:80")
	cfg, err = LoadWorker()
	if want := []string{"seed:9090", "hooks.internal:80"}; err != nil || !slices.Equal(cfg.WebhookAllowedHosts, want) {
		t.Errorf("WebhookAllowedHosts = %v, %v; want %v", cfg.WebhookAllowedHosts, err, want)
	}

	t.Setenv("EVENT_RETENTION_DAYS", "30")
	cfg, err = LoadWorker()
	if err != nil || cfg.EventRetention != 30*24*time.Hour {
		t.Errorf("LoadWorker() = %v, %v; want 30 days", cfg.EventRetention, err)
	}
}

func TestLoadWorkerRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name        string
		rabbitMQURL string
		emailFrom   string
		retention   string
		hosts       string
	}{
		{name: "missing rabbitmq url", rabbitMQURL: "", emailFrom: ""},
		{name: "email from with display name", rabbitMQURL: "amqp://localhost", emailFrom: "Eventra <a@b.com>"},
		{name: "email from not an address", rabbitMQURL: "amqp://localhost", emailFrom: "nope"},
		{name: "retention not a number", rabbitMQURL: "amqp://localhost", retention: "a week"},
		{name: "retention zero", rabbitMQURL: "amqp://localhost", retention: "0"},
		{name: "retention negative", rabbitMQURL: "amqp://localhost", retention: "-3"},
		{name: "allowed host without a port", rabbitMQURL: "amqp://localhost", hosts: "seed"},
		{name: "allowed host with an empty item", rabbitMQURL: "amqp://localhost", hosts: "seed:9090,"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", testDatabaseURL)
			t.Setenv("RABBITMQ_URL", tc.rabbitMQURL)
			t.Setenv("EMAIL_FROM", tc.emailFrom)
			t.Setenv("EVENT_RETENTION_DAYS", tc.retention)
			t.Setenv("WEBHOOK_ALLOWED_HOSTS", tc.hosts)

			if _, err := LoadWorker(); err == nil {
				t.Error("LoadWorker() returned no error, want one")
			}
		})
	}
}

func TestLoadAPI(t *testing.T) {
	t.Setenv("DATABASE_URL", testDatabaseURL)
	t.Setenv("REDIS_URL", "redis://localhost:6379/0")
	t.Setenv("EVENT_RATE_LIMIT_PER_SECOND", "")
	t.Setenv("EVENT_RATE_LIMIT_BURST", "")

	cfg, err := LoadAPI()
	if err != nil {
		t.Fatalf("LoadAPI() returned error: %v", err)
	}
	if cfg.EventRatePerSecond != 20 || cfg.EventRateBurst != 100 {
		t.Errorf("defaults = %v/s burst %d, want 20/s burst 100", cfg.EventRatePerSecond, cfg.EventRateBurst)
	}

	t.Setenv("EVENT_RATE_LIMIT_PER_SECOND", "0.5")
	t.Setenv("EVENT_RATE_LIMIT_BURST", "5")
	cfg, err = LoadAPI()
	if err != nil || cfg.EventRatePerSecond != 0.5 || cfg.EventRateBurst != 5 {
		t.Errorf("LoadAPI() = %v/s burst %d, err %v; want 0.5/s burst 5", cfg.EventRatePerSecond, cfg.EventRateBurst, err)
	}
}

func TestLoadAPIInvalid(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{name: "missing redis url", key: "REDIS_URL", value: ""},
		{name: "zero rate", key: "EVENT_RATE_LIMIT_PER_SECOND", value: "0"},
		{name: "text rate", key: "EVENT_RATE_LIMIT_PER_SECOND", value: "fast"},
		{name: "NaN rate", key: "EVENT_RATE_LIMIT_PER_SECOND", value: "NaN"},
		{name: "infinite rate", key: "EVENT_RATE_LIMIT_PER_SECOND", value: "Inf"},
		{name: "tiny rate", key: "EVENT_RATE_LIMIT_PER_SECOND", value: "1e-300"},
		{name: "zero burst", key: "EVENT_RATE_LIMIT_BURST", value: "0"},
		{name: "fractional burst", key: "EVENT_RATE_LIMIT_BURST", value: "1.5"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", testDatabaseURL)
			t.Setenv("REDIS_URL", "redis://localhost:6379/0")
			t.Setenv(tc.key, tc.value)
			if _, err := LoadAPI(); err == nil {
				t.Errorf("LoadAPI() with %s=%q returned no error", tc.key, tc.value)
			}
		})
	}
}
