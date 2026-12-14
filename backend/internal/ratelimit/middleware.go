package ratelimit

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/paras1105tyagi/eventra/backend/internal/httpjson"
)

var limitedTotal = promauto.NewCounter(prometheus.CounterOpts{
	Name: "eventra_rate_limited_requests_total",
	Help: "Requests rejected with 429 because an organization exceeded its rate limit.",
})

func Middleware(limiter Limiter, logger *slog.Logger, keyFor func(*http.Request) (string, bool)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key, ok := keyFor(r)
			if !ok {
				next.ServeHTTP(w, r)
				return
			}

			decision, err := limiter.Allow(r.Context(), key)
			if err != nil {
				logger.Error("rate limiter failed, allowing request", "error", err)
				next.ServeHTTP(w, r)
				return
			}

			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(decision.Limit))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(decision.Remaining))
			if !decision.Allowed {
				limitedTotal.Inc()
				seconds := max(1, int(math.Ceil(decision.RetryAfter.Seconds())))
				w.Header().Set("Retry-After", strconv.Itoa(seconds))
				httpjson.Error(w, http.StatusTooManyRequests, "rate_limited", "too many events; retry after "+strconv.Itoa(seconds)+"s")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
