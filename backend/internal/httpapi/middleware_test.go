package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/prometheus/common/expfmt"
)

func TestRequestMetricsUseRoutePatterns(t *testing.T) {
	orgs := chi.NewRouter()
	orgs.Get("/events/{eventID}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})
	router := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), fakePinger{}, Routes{
		Auth:   http.NotFoundHandler(),
		Orgs:   orgs,
		Events: http.NotFoundHandler(),
		Admin:  http.NotFoundHandler(),
	})

	paths := []string{
		"/api/v1/orgs/0193f7a1-0000-7000-8000-000000000001/events/0193f7a1-0000-7000-8000-0000000000aa",
		"/api/v1/orgs/0193f7a1-0000-7000-8000-000000000002/events/0193f7a1-0000-7000-8000-0000000000bb",
		"/no/such/route/12345",
	}
	for _, path := range paths {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	pattern := "/api/v1/orgs/{orgID}/events/{eventID}"
	if got := testutil.ToFloat64(requestsTotal.WithLabelValues(http.MethodGet, pattern, "418")); got != 2 {
		t.Errorf("requests for %s = %v, want 2", pattern, got)
	}
	if got := testutil.ToFloat64(requestsTotal.WithLabelValues(http.MethodGet, "unmatched", "404")); got != 1 {
		t.Errorf("unmatched requests = %v, want 1", got)
	}

	out, err := testutil.CollectAndFormat(requestsTotal, expfmt.TypeTextPlain)
	if err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	for _, raw := range []string{"0193f7a1", "12345"} {
		if strings.Contains(string(out), raw) {
			t.Errorf("metrics contain raw path segment %q:\n%s", raw, out)
		}
	}
}
