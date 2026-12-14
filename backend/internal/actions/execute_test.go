package actions

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func testDelivery() Delivery {
	return Delivery{
		ID:         uuid.New(),
		EventID:    uuid.New(),
		EventName:  "order.created",
		Payload:    json.RawMessage(`{"order_id":123,"total":499}`),
		ReceivedAt: time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC),
	}
}

func webhookConfig(url string) json.RawMessage {
	return json.RawMessage(`{"url":"` + url + `"}`)
}

func TestWebhookSendsEvent(t *testing.T) {
	type received struct {
		method      string
		contentType string
		deliveryID  string
		body        webhookBody
	}
	got := make(chan received, 1)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body webhookBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode webhook body: %v", err)
		}
		got <- received{r.Method, r.Header.Get("Content-Type"), r.Header.Get("Eventra-Delivery-Id"), body}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	delivery := testDelivery()
	if err := (Webhook{}).Execute(context.Background(), webhookConfig(server.URL), delivery); err != nil {
		t.Fatalf("Execute() returned error: %v", err)
	}

	r := <-got
	if r.method != http.MethodPost || r.contentType != "application/json" {
		t.Errorf("request = %s %s, want POST application/json", r.method, r.contentType)
	}
	if r.deliveryID != delivery.ID.String() {
		t.Errorf("Eventra-Delivery-Id = %q, want %q", r.deliveryID, delivery.ID)
	}
	if r.body.EventID != delivery.EventID || r.body.EventName != "order.created" || string(r.body.Payload) != `{"order_id":123,"total":499}` {
		t.Errorf("body = %+v, want the event", r.body)
	}
}

func TestWebhookFailures(t *testing.T) {
	tests := []struct {
		name          string
		handler       http.HandlerFunc
		wantErr       string
		wantPermanent bool
	}{
		{name: "server error is retried", handler: statusHandler(http.StatusServiceUnavailable), wantErr: "status 503"},
		{name: "rate limit is retried", handler: statusHandler(http.StatusTooManyRequests), wantErr: "status 429"},
		{name: "request timeout is retried", handler: statusHandler(http.StatusRequestTimeout), wantErr: "status 408"},
		{name: "not found is permanent", handler: statusHandler(http.StatusNotFound), wantErr: "status 404", wantPermanent: true},
		{name: "unauthorized is permanent", handler: statusHandler(http.StatusUnauthorized), wantErr: "status 401", wantPermanent: true},
		{name: "redirect is not followed and is permanent", handler: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://example.com/elsewhere", http.StatusFound)
		}, wantErr: "status 302", wantPermanent: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(tc.handler)
			defer server.Close()

			err := (Webhook{Client: NewWebhookClient()}).Execute(context.Background(), webhookConfig(server.URL), testDelivery())
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %v, want it to contain %q", err, tc.wantErr)
			}
			if IsPermanent(err) != tc.wantPermanent {
				t.Errorf("IsPermanent(%v) = %v, want %v", err, IsPermanent(err), tc.wantPermanent)
			}
		})
	}
}

func statusHandler(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }
}

func TestWebhookTimeout(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer server.Close()
	defer close(release)

	client := NewWebhookClient()
	client.Timeout = 200 * time.Millisecond

	err := (Webhook{Client: client}).Execute(context.Background(), webhookConfig(server.URL), testDelivery())
	if err == nil || !strings.Contains(err.Error(), "webhook request failed") {
		t.Errorf("error = %v, want a request failure", err)
	}
	if IsPermanent(err) {
		t.Errorf("a timeout must be retried, got a permanent error")
	}
}

func TestWebhookErrorHidesURLSecrets(t *testing.T) {
	url := "http://127.0.0.1:1/hooks?token=super-secret"
	err := (Webhook{}).Execute(context.Background(), webhookConfig(url), testDelivery())
	if err == nil {
		t.Fatal("Execute() returned no error for an unreachable host")
	}
	if strings.Contains(err.Error(), "super-secret") {
		t.Errorf("error %q leaks the url query", err)
	}
	if IsPermanent(err) {
		t.Errorf("an unreachable host must be retried, got a permanent error")
	}
}

func TestEmailSendsThroughSMTP(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	ctx := context.Background()

	mailpit, err := testcontainers.Run(ctx, "axllent/mailpit:latest",
		testcontainers.WithExposedPorts("1025/tcp", "8025/tcp"),
		testcontainers.WithWaitStrategy(wait.ForAll(
			wait.ForListeningPort("1025/tcp"),
			wait.ForHTTP("/api/v1/messages").WithPort("8025/tcp"),
		)),
	)
	testcontainers.CleanupContainer(t, mailpit)
	if err != nil {
		t.Fatalf("start mailpit: %v", err)
	}

	smtpAddr, err := mailpit.PortEndpoint(ctx, "1025/tcp", "")
	if err != nil {
		t.Fatalf("smtp endpoint: %v", err)
	}
	apiURL, err := mailpit.PortEndpoint(ctx, "8025/tcp", "http")
	if err != nil {
		t.Fatalf("api endpoint: %v", err)
	}

	email := Email{SMTPAddr: smtpAddr, From: "no-reply@eventra.local"}
	config := json.RawMessage(`{"to":"ops@shop.com","subject":"New order ✓"}`)
	delivery := testDelivery()
	if err := email.Execute(ctx, config, delivery); err != nil {
		t.Fatalf("Execute() returned error: %v", err)
	}

	type messageList struct {
		Messages []struct {
			ID      string `json:"ID"`
			Subject string `json:"Subject"`
			To      []struct {
				Address string `json:"Address"`
			} `json:"To"`
		} `json:"messages"`
	}
	list := getJSON[messageList](t, apiURL+"/api/v1/messages")
	if len(list.Messages) != 1 {
		t.Fatalf("mailpit has %d messages, want 1", len(list.Messages))
	}
	msg := list.Messages[0]
	if msg.Subject != "New order ✓" || len(msg.To) != 1 || msg.To[0].Address != "ops@shop.com" {
		t.Errorf("message = %+v, want subject %q to ops@shop.com", msg, "New order ✓")
	}

	type messageDetail struct {
		Text string `json:"Text"`
	}
	detail := getJSON[messageDetail](t, apiURL+"/api/v1/message/"+msg.ID)
	for _, want := range []string{"order.created", delivery.EventID.String(), `"order_id": 123`} {
		if !strings.Contains(detail.Text, want) {
			t.Errorf("email body does not contain %q:\n%s", want, detail.Text)
		}
	}
}

func TestEmailWithoutSMTPConfigFails(t *testing.T) {
	err := (Email{}).Execute(context.Background(), json.RawMessage(`{"to":"a@b.com","subject":"x"}`), testDelivery())
	if err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Errorf("error = %v, want not configured", err)
	}
	if !IsPermanent(err) {
		t.Errorf("missing email configuration must not be retried")
	}
}

func TestUnknownActionTypeIsPermanent(t *testing.T) {
	err := DefaultRegistry().Execute(context.Background(), "sms", json.RawMessage(`{}`), testDelivery())
	if err == nil || !IsPermanent(err) {
		t.Errorf("error = %v, want a permanent error", err)
	}
}

func getJSON[T any](t *testing.T, url string) T {
	t.Helper()
	var value T
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("GET %s: status %d: %s", url, resp.StatusCode, body)
	}
	if err := json.NewDecoder(resp.Body).Decode(&value); err != nil {
		t.Fatalf("decode %s: %v", url, err)
	}
	return value
}
