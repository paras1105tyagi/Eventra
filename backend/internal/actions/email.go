package actions

import (
	"encoding/json"
	"errors"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxEmailLength   = 254
	maxSubjectLength = 200
)

type EmailConfig struct {
	To      string `json:"to"`
	Subject string `json:"subject"`
}

type Email struct{}

func (Email) Type() string {
	return "email"
}

func (Email) ValidateConfig(raw json.RawMessage) (json.RawMessage, error) {
	cfg, err := decodeConfig[EmailConfig](raw)
	if err != nil {
		return nil, err
	}

	cfg.To = strings.TrimSpace(cfg.To)
	cfg.Subject = strings.TrimSpace(cfg.Subject)

	addr, err := mail.ParseAddress(cfg.To)
	if err != nil || addr.Address != cfg.To || len(cfg.To) > maxEmailLength {
		return nil, errors.New("config.to must be a valid email address")
	}
	if cfg.Subject == "" || utf8.RuneCountInString(cfg.Subject) > maxSubjectLength || strings.ContainsFunc(cfg.Subject, unicode.IsControl) {
		return nil, errors.New("config.subject must be 1-200 characters with no control characters")
	}

	return json.Marshal(cfg)
}
