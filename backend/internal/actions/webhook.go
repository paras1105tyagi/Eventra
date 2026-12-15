package actions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	maxURLLength        = 2048
	webhookTimeout      = 10 * time.Second
	maxResponseBodyRead = 64 << 10
)

type WebhookConfig struct {
	URL string `json:"url"`
}

type Webhook struct {
	Client *http.Client
}

func NewWebhookClient() *http.Client {
	return &http.Client{
		Timeout: webhookTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (Webhook) Type() string {
	return "webhook"
}

func (Webhook) ValidateConfig(raw json.RawMessage) (json.RawMessage, error) {
	cfg, err := decodeConfig[WebhookConfig](raw)
	if err != nil {
		return nil, err
	}

	cfg.URL = strings.TrimSpace(cfg.URL)
	if cfg.URL == "" {
		return nil, errors.New("config.url is required")
	}
	if len(cfg.URL) > maxURLLength {
		return nil, errors.New("config.url is too long")
	}

	u, err := url.Parse(cfg.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, errors.New("config.url must be an absolute http or https URL")
	}

	return json.Marshal(cfg)
}

type webhookBody struct {
	EventID    uuid.UUID       `json:"event_id"`
	EventName  string          `json:"event_name"`
	Payload    json.RawMessage `json:"payload"`
	ReceivedAt time.Time       `json:"received_at"`
}

func (w Webhook) Execute(ctx context.Context, config json.RawMessage, delivery Delivery) error {
	var cfg WebhookConfig
	if err := json.Unmarshal(config, &cfg); err != nil {
		return Permanent(fmt.Errorf("decode webhook config: %w", err))
	}

	body, err := json.Marshal(webhookBody{
		EventID:    delivery.EventID,
		EventName:  delivery.EventName,
		Payload:    delivery.Payload,
		ReceivedAt: delivery.ReceivedAt.UTC(),
	})
	if err != nil {
		return fmt.Errorf("encode webhook body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(body))
	if err != nil {
		return Permanent(errors.New("invalid webhook url"))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Eventra/1.0")
	req.Header.Set("Eventra-Delivery-Id", delivery.ID.String())

	client := w.Client
	if client == nil {
		client = NewWebhookClient()
	}

	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrBlockedAddress) {
			return Permanent(ErrBlockedAddress)
		}
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("webhook request failed: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBodyRead))

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		err := fmt.Errorf("webhook returned status %d", resp.StatusCode)
		if !retryableStatus(resp.StatusCode) {
			return Permanent(err)
		}
		return err
	}
	return nil
}
