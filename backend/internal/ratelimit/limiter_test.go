package ratelimit

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func newRedis(t *testing.T) *redis.Client {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	ctx := context.Background()
	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "redis:8-alpine",
			ExposedPorts: []string{"6379/tcp"},
			WaitingFor:   wait.ForLog("Ready to accept connections"),
		},
		Started: true,
	})
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start redis container: %v", err)
	}
	endpoint, err := container.Endpoint(ctx, "")
	if err != nil {
		t.Fatalf("get redis endpoint: %v", err)
	}
	client := redis.NewClient(&redis.Options{Addr: endpoint})
	t.Cleanup(func() { client.Close() })
	return client
}

func TestRedis(t *testing.T) {
	client := newRedis(t)
	ctx := context.Background()

	t.Run("allows the burst then rejects", func(t *testing.T) {
		limiter := NewRedis(client, Rule{PerSecond: 1, Burst: 3})
		for i := range 3 {
			d, err := limiter.Allow(ctx, "burst")
			if err != nil || !d.Allowed {
				t.Fatalf("request %d: decision %+v, err %v; want allowed", i+1, d, err)
			}
			if d.Remaining != 2-i {
				t.Errorf("request %d remaining = %d, want %d", i+1, d.Remaining, 2-i)
			}
		}
		d, err := limiter.Allow(ctx, "burst")
		if err != nil || d.Allowed {
			t.Fatalf("4th request: decision %+v, err %v; want rejected", d, err)
		}
		if d.RetryAfter <= 0 || d.RetryAfter > time.Second {
			t.Errorf("RetryAfter = %v, want within (0, 1s]", d.RetryAfter)
		}
	})

	t.Run("refills over time", func(t *testing.T) {
		limiter := NewRedis(client, Rule{PerSecond: 20, Burst: 1})
		if d, _ := limiter.Allow(ctx, "refill"); !d.Allowed {
			t.Fatal("first request rejected")
		}
		if d, _ := limiter.Allow(ctx, "refill"); d.Allowed {
			t.Fatal("second immediate request allowed")
		}
		time.Sleep(80 * time.Millisecond)
		if d, _ := limiter.Allow(ctx, "refill"); !d.Allowed {
			t.Error("request after refill rejected")
		}
	})

	t.Run("keys are independent", func(t *testing.T) {
		limiter := NewRedis(client, Rule{PerSecond: 1, Burst: 1})
		limiter.Allow(ctx, "tenant-a")
		if d, _ := limiter.Allow(ctx, "tenant-b"); !d.Allowed {
			t.Error("tenant-b limited by tenant-a's usage")
		}
	})

	t.Run("concurrent requests never exceed the burst", func(t *testing.T) {
		limiter := NewRedis(client, Rule{PerSecond: 0.001, Burst: 10})
		var mu sync.Mutex
		var wg sync.WaitGroup
		allowed := 0
		for range 50 {
			wg.Go(func() {
				d, err := limiter.Allow(ctx, "race")
				if err == nil && d.Allowed {
					mu.Lock()
					allowed++
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		if allowed != 10 {
			t.Errorf("allowed = %d, want exactly 10", allowed)
		}
	})

	t.Run("sets an expiry on the bucket", func(t *testing.T) {
		limiter := NewRedis(client, Rule{PerSecond: 10, Burst: 5})
		limiter.Allow(ctx, "ttl")
		ttl, err := client.PTTL(ctx, "ratelimit:ttl").Result()
		if err != nil || ttl <= 0 || ttl > 2*time.Second {
			t.Errorf("ttl = %v, err %v; want a short positive expiry", ttl, err)
		}
	})
}

func TestMemory(t *testing.T) {
	now := time.Unix(1000, 0)
	limiter := NewMemory(Rule{PerSecond: 2, Burst: 2})
	limiter.now = func() time.Time { return now }
	ctx := context.Background()

	for i := range 2 {
		if d, _ := limiter.Allow(ctx, "k"); !d.Allowed {
			t.Fatalf("request %d rejected", i+1)
		}
	}
	d, _ := limiter.Allow(ctx, "k")
	if d.Allowed || d.RetryAfter != 500*time.Millisecond {
		t.Fatalf("decision = %+v, want rejected with 500ms wait", d)
	}
	now = now.Add(500 * time.Millisecond)
	if d, _ := limiter.Allow(ctx, "k"); !d.Allowed {
		t.Error("request after refill rejected")
	}
	if d, _ := limiter.Allow(ctx, "other"); !d.Allowed {
		t.Error("separate key limited")
	}
}

type failing struct{}

func (failing) Allow(context.Context, string) (Decision, error) {
	return Decision{}, errors.New("redis down")
}

func TestFallbackUsesBackupWhenPrimaryFails(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	limiter := NewFallback(failing{}, NewMemory(Rule{PerSecond: 0.001, Burst: 1}), logger)
	ctx := context.Background()
	if d, err := limiter.Allow(ctx, "k"); err != nil || !d.Allowed {
		t.Fatalf("first request: %+v, %v; want allowed by backup", d, err)
	}
	if d, err := limiter.Allow(ctx, "k"); err != nil || d.Allowed {
		t.Errorf("second request: %+v, %v; want rejected by backup", d, err)
	}
}

type fixed struct {
	decision Decision
	err      error
}

func (f fixed) Allow(context.Context, string) (Decision, error) { return f.decision, f.err }

func TestMiddleware(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	keyed := func(*http.Request) (string, bool) { return "org", true }
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusAccepted) })

	tests := []struct {
		name        string
		limiter     Limiter
		keyFor      func(*http.Request) (string, bool)
		wantStatus  int
		wantRetry   string
		wantLimitHd string
	}{
		{name: "allowed", limiter: fixed{decision: Decision{Allowed: true, Limit: 100, Remaining: 99}}, keyFor: keyed, wantStatus: http.StatusAccepted, wantLimitHd: "100"},
		{name: "rejected", limiter: fixed{decision: Decision{Limit: 100, RetryAfter: 1500 * time.Millisecond}}, keyFor: keyed, wantStatus: http.StatusTooManyRequests, wantRetry: "2", wantLimitHd: "100"},
		{name: "short wait rounds up to 1s", limiter: fixed{decision: Decision{Limit: 100, RetryAfter: 10 * time.Millisecond}}, keyFor: keyed, wantStatus: http.StatusTooManyRequests, wantRetry: "1", wantLimitHd: "100"},
		{name: "limiter error lets the request through", limiter: fixed{err: errors.New("boom")}, keyFor: keyed, wantStatus: http.StatusAccepted},
		{name: "no key skips limiting", limiter: fixed{decision: Decision{}}, keyFor: func(*http.Request) (string, bool) { return "", false }, wantStatus: http.StatusAccepted},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			Middleware(tc.limiter, logger, tc.keyFor)(ok).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if got := rec.Header().Get("Retry-After"); got != tc.wantRetry {
				t.Errorf("Retry-After = %q, want %q", got, tc.wantRetry)
			}
			if got := rec.Header().Get("X-RateLimit-Limit"); got != tc.wantLimitHd {
				t.Errorf("X-RateLimit-Limit = %q, want %q", got, tc.wantLimitHd)
			}
		})
	}
}
