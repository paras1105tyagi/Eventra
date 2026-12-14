package actions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxEmailLength   = 254
	maxSubjectLength = 200
	smtpTimeout      = 10 * time.Second
)

type EmailConfig struct {
	To      string `json:"to"`
	Subject string `json:"subject"`
}

type Email struct {
	SMTPAddr string
	From     string
}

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

func (e Email) Execute(ctx context.Context, config json.RawMessage, delivery Delivery) error {
	if e.SMTPAddr == "" || e.From == "" {
		return Permanent(errors.New("email sending is not configured"))
	}

	var cfg EmailConfig
	if err := json.Unmarshal(config, &cfg); err != nil {
		return Permanent(fmt.Errorf("decode email config: %w", err))
	}

	message, err := buildMessage(e.From, cfg, delivery)
	if err != nil {
		return Permanent(err)
	}

	ctx, cancel := context.WithTimeout(ctx, smtpTimeout)
	defer cancel()

	if err := sendMail(ctx, e.SMTPAddr, e.From, cfg.To, message); err != nil {
		return smtpPermanent(fmt.Errorf("send email: %w", err))
	}
	return nil
}

func buildMessage(from string, cfg EmailConfig, delivery Delivery) ([]byte, error) {
	var payload bytes.Buffer
	if err := json.Indent(&payload, delivery.Payload, "", "  "); err != nil {
		return nil, fmt.Errorf("format payload: %w", err)
	}

	var msg bytes.Buffer
	fmt.Fprintf(&msg, "From: %s\r\n", from)
	fmt.Fprintf(&msg, "To: %s\r\n", cfg.To)
	fmt.Fprintf(&msg, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", cfg.Subject))
	fmt.Fprintf(&msg, "Date: %s\r\n", time.Now().UTC().Format(time.RFC1123Z))
	fmt.Fprintf(&msg, "Message-ID: <%s@eventra>\r\n", delivery.ID)
	msg.WriteString("MIME-Version: 1.0\r\n")
	msg.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	msg.WriteString("\r\n")
	fmt.Fprintf(&msg, "Event: %s\r\n", delivery.EventName)
	fmt.Fprintf(&msg, "Event ID: %s\r\n", delivery.EventID)
	fmt.Fprintf(&msg, "Received at: %s\r\n\r\n", delivery.ReceivedAt.UTC().Format(time.RFC3339))
	msg.WriteString("Payload:\r\n")
	msg.WriteString(strings.ReplaceAll(payload.String(), "\n", "\r\n"))
	msg.WriteString("\r\n")
	return msg.Bytes(), nil
}

func sendMail(ctx context.Context, addr, from, to string, message []byte) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid smtp address: %w", err)
	}

	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer client.Close()

	if err := client.Mail(from); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(message); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}
