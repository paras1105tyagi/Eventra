package actions

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

const maxURLLength = 2048

type WebhookConfig struct {
	URL string `json:"url"`
}

type Webhook struct{}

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
