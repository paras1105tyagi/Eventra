package config

import (
	"log/slog"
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
	}{
		{name: "missing rabbitmq url", rabbitMQURL: "", emailFrom: ""},
		{name: "email from with display name", rabbitMQURL: "amqp://localhost", emailFrom: "Eventra <a@b.com>"},
		{name: "email from not an address", rabbitMQURL: "amqp://localhost", emailFrom: "nope"},
		{name: "retention not a number", rabbitMQURL: "amqp://localhost", retention: "a week"},
		{name: "retention zero", rabbitMQURL: "amqp://localhost", retention: "0"},
		{name: "retention negative", rabbitMQURL: "amqp://localhost", retention: "-3"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", testDatabaseURL)
			t.Setenv("RABBITMQ_URL", tc.rabbitMQURL)
			t.Setenv("EMAIL_FROM", tc.emailFrom)
			t.Setenv("EVENT_RETENTION_DAYS", tc.retention)

			if _, err := LoadWorker(); err == nil {
				t.Error("LoadWorker() returned no error, want one")
			}
		})
	}
}
