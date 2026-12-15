package config

import (
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	AppEnv      string
	HTTPAddr    string
	LogLevel    slog.Level
	DatabaseURL string
}

func Load() (Config, error) {
	cfg := Config{
		AppEnv:      getEnv("APP_ENV", "development"),
		HTTPAddr:    getEnv("HTTP_ADDR", ":8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
	}

	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}

	if cfg.AppEnv != "development" && cfg.AppEnv != "production" {
		return Config{}, fmt.Errorf("invalid APP_ENV %q: must be development or production", cfg.AppEnv)
	}

	level := getEnv("LOG_LEVEL", "info")
	if err := cfg.LogLevel.UnmarshalText([]byte(level)); err != nil {
		return Config{}, fmt.Errorf("invalid LOG_LEVEL %q: %w", level, err)
	}

	return cfg, nil
}

type APIConfig struct {
	Config
	RedisURL           string
	MetricsAddr        string
	EventRatePerSecond float64
	EventRateBurst     int
}

func LoadAPI() (APIConfig, error) {
	base, err := Load()
	if err != nil {
		return APIConfig{}, err
	}

	cfg := APIConfig{Config: base, RedisURL: os.Getenv("REDIS_URL"), MetricsAddr: getEnv("API_METRICS_ADDR", ":9464")}
	if cfg.RedisURL == "" {
		return APIConfig{}, fmt.Errorf("REDIS_URL is required")
	}

	rawRate := getEnv("EVENT_RATE_LIMIT_PER_SECOND", "20")
	rate, err := strconv.ParseFloat(rawRate, 64)
	if err != nil || math.IsNaN(rate) || rate < 0.001 || rate > 100000 {
		return APIConfig{}, fmt.Errorf("invalid EVENT_RATE_LIMIT_PER_SECOND %q: must be a number between 0.001 and 100000", rawRate)
	}
	cfg.EventRatePerSecond = rate

	rawBurst := getEnv("EVENT_RATE_LIMIT_BURST", "100")
	burst, err := strconv.Atoi(rawBurst)
	if err != nil || burst < 1 || burst > 100000 {
		return APIConfig{}, fmt.Errorf("invalid EVENT_RATE_LIMIT_BURST %q: must be a whole number between 1 and 100000", rawBurst)
	}
	cfg.EventRateBurst = burst

	return cfg, nil
}

type WorkerConfig struct {
	Config
	RabbitMQURL         string
	SMTPAddr            string
	EmailFrom           string
	MetricsAddr         string
	EventRetention      time.Duration
	WebhookAllowedHosts []string
}

func LoadWorker() (WorkerConfig, error) {
	base, err := Load()
	if err != nil {
		return WorkerConfig{}, err
	}

	cfg := WorkerConfig{
		Config:      base,
		RabbitMQURL: os.Getenv("RABBITMQ_URL"),
		SMTPAddr:    net.JoinHostPort(getEnv("SMTP_HOST", "localhost"), getEnv("SMTP_PORT", "1025")),
		EmailFrom:   getEnv("EMAIL_FROM", "no-reply@eventra.local"),
		MetricsAddr: getEnv("WORKER_METRICS_ADDR", ":9465"),
	}

	if cfg.RabbitMQURL == "" {
		return WorkerConfig{}, fmt.Errorf("RABBITMQ_URL is required")
	}

	addr, err := mail.ParseAddress(cfg.EmailFrom)
	if err != nil || addr.Address != cfg.EmailFrom {
		return WorkerConfig{}, fmt.Errorf("invalid EMAIL_FROM %q: must be a plain email address", cfg.EmailFrom)
	}

	rawDays := getEnv("EVENT_RETENTION_DAYS", "7")
	days, err := strconv.Atoi(rawDays)
	if err != nil || days < 1 || days > 3650 {
		return WorkerConfig{}, fmt.Errorf("invalid EVENT_RETENTION_DAYS %q: must be a whole number of days between 1 and 3650", rawDays)
	}
	cfg.EventRetention = time.Duration(days) * 24 * time.Hour

	cfg.WebhookAllowedHosts, err = parseHostPorts(os.Getenv("WEBHOOK_ALLOWED_HOSTS"))
	if err != nil {
		return WorkerConfig{}, fmt.Errorf("invalid WEBHOOK_ALLOWED_HOSTS: %w", err)
	}

	return cfg, nil
}

func parseHostPorts(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var hosts []string
	for item := range strings.SplitSeq(raw, ",") {
		item = strings.TrimSpace(item)
		host, port, err := net.SplitHostPort(item)
		if err != nil || host == "" || port == "" {
			return nil, fmt.Errorf("%q must look like host:port", item)
		}
		hosts = append(hosts, item)
	}
	return hosts, nil
}

func (c Config) IsProduction() bool {
	return c.AppEnv == "production"
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && value != "" {
		return value
	}
	return fallback
}
