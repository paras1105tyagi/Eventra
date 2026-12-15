package actions

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
)

func TestIsPublicAddress(t *testing.T) {
	tests := []struct {
		addr string
		want bool
	}{
		{"8.8.8.8", true},
		{"140.238.1.2", true},
		{"172.15.255.255", true},
		{"172.32.0.1", true},
		{"2606:4700:4700::1111", true},
		{"127.0.0.1", false},
		{"127.8.8.8", false},
		{"10.0.0.5", false},
		{"172.18.0.3", false},
		{"192.168.1.1", false},
		{"169.254.169.254", false},
		{"192.0.0.192", false},
		{"100.64.0.1", false},
		{"198.18.0.1", false},
		{"0.0.0.0", false},
		{"0.1.2.3", false},
		{"224.0.0.1", false},
		{"255.255.255.255", false},
		{"::", false},
		{"::1", false},
		{"::ffff:127.0.0.1", false},
		{"::ffff:169.254.169.254", false},
		{"fe80::1", false},
		{"fd00:c1::a9fe:a9fe", false},
		{"64:ff9b::7f00:1", false},
		{"2002:7f00:1::", false},
		{"ff02::1", false},
	}

	for _, tc := range tests {
		t.Run(tc.addr, func(t *testing.T) {
			if got := isPublicAddress(netip.MustParseAddr(tc.addr)); got != tc.want {
				t.Errorf("isPublicAddress(%s) = %v, want %v", tc.addr, got, tc.want)
			}
		})
	}
}

func TestPublicWebhookClientBlocksInternalAddresses(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer server.Close()
	port := server.URL[strings.LastIndex(server.URL, ":"):]

	urls := map[string]string{
		"loopback ip":        "http://127.0.0.1" + port,
		"name for loopback":  "http://localhost" + port,
		"ipv4 in ipv6":       "http://[::ffff:127.0.0.1]" + port,
		"unspecified":        "http://0.0.0.0" + port,
		"cloud metadata":     "http://169.254.169.254/opc/v2/instance/",
		"https to private":   "https://10.0.0.1/",
		"userinfo in front":  "http://example.com@127.0.0.1" + port,
		"allowed port only":  "http://127.0.0.1:1",
		"uppercase loopback": "http://LOCALHOST" + port,
	}

	webhook := Webhook{Client: NewPublicWebhookClient([]string{"seed:9090"})}
	for name, url := range urls {
		t.Run(name, func(t *testing.T) {
			err := webhook.Execute(context.Background(), webhookConfig(url), testDelivery())
			if err == nil || err.Error() != ErrBlockedAddress.Error() {
				t.Errorf("error = %v, want exactly %q", err, ErrBlockedAddress)
			}
			if !IsPermanent(err) {
				t.Errorf("a blocked address must not be retried, got %v", err)
			}
		})
	}
	if calls.Load() != 0 {
		t.Errorf("internal server was called %d times, want 0", calls.Load())
	}
}

func TestPublicWebhookClientAllowsListedHost(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) })
	allowed := httptest.NewServer(handler)
	defer allowed.Close()
	other := httptest.NewServer(handler)
	defer other.Close()

	webhook := Webhook{Client: NewPublicWebhookClient([]string{strings.TrimPrefix(allowed.URL, "http://")})}

	if err := webhook.Execute(context.Background(), webhookConfig(allowed.URL), testDelivery()); err != nil {
		t.Errorf("listed host returned error: %v", err)
	}
	if err := webhook.Execute(context.Background(), webhookConfig(other.URL), testDelivery()); err == nil {
		t.Error("another port on the same machine was allowed, want it blocked")
	}
	if calls.Load() != 1 {
		t.Errorf("servers were called %d times, want 1", calls.Load())
	}
}

func TestPublicWebhookClientIgnoresProxy(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	if NewPublicWebhookClient(nil).Transport.(*http.Transport).Proxy != nil {
		t.Error("the guarded client must connect directly, not through a proxy")
	}
}
