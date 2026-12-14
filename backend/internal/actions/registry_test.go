package actions

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateConfig(t *testing.T) {
	registry := DefaultRegistry()

	tests := []struct {
		name       string
		actionType string
		config     string
		want       string
		wantErr    string
	}{
		{name: "webhook https", actionType: "webhook", config: `{"url":" https://shop.com/hooks "}`, want: `{"url":"https://shop.com/hooks"}`},
		{name: "webhook http with port", actionType: "webhook", config: `{"url":"http://localhost:9000/x"}`, want: `{"url":"http://localhost:9000/x"}`},
		{name: "webhook missing url", actionType: "webhook", config: `{}`, wantErr: "config.url is required"},
		{name: "webhook relative url", actionType: "webhook", config: `{"url":"/hooks"}`, wantErr: "absolute http or https"},
		{name: "webhook ftp url", actionType: "webhook", config: `{"url":"ftp://shop.com"}`, wantErr: "absolute http or https"},
		{name: "webhook no host", actionType: "webhook", config: `{"url":"https://"}`, wantErr: "absolute http or https"},
		{name: "webhook url too long", actionType: "webhook", config: `{"url":"https://a.com/` + strings.Repeat("a", 2048) + `"}`, wantErr: "too long"},
		{name: "webhook unknown field", actionType: "webhook", config: `{"url":"https://a.com","secret":"x"}`, wantErr: "known fields"},
		{name: "webhook array config", actionType: "webhook", config: `[1]`, wantErr: "known fields"},
		{name: "missing config", actionType: "webhook", config: ``, wantErr: "config is required"},
		{name: "email valid", actionType: "email", config: `{"to":"ops@shop.com","subject":" New order "}`, want: `{"to":"ops@shop.com","subject":"New order"}`},
		{name: "email bad address", actionType: "email", config: `{"to":"not-an-email","subject":"x"}`, wantErr: "valid email address"},
		{name: "email display name", actionType: "email", config: `{"to":"Ops <ops@shop.com>","subject":"x"}`, wantErr: "valid email address"},
		{name: "email empty subject", actionType: "email", config: `{"to":"ops@shop.com","subject":"  "}`, wantErr: "config.subject"},
		{name: "email subject with newline", actionType: "email", config: `{"to":"ops@shop.com","subject":"a\nBcc: x@y.com"}`, wantErr: "config.subject"},
		{name: "unknown type", actionType: "slack", config: `{}`, wantErr: "type must be one of: email, webhook"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := registry.ValidateConfig(tc.actionType, json.RawMessage(tc.config))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateConfig() returned error: %v", err)
			}
			if string(got) != tc.want {
				t.Errorf("normalized config = %s, want %s", got, tc.want)
			}
		})
	}
}
