package executions

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	attemptsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "eventra_action_attempts_total",
		Help: "Action attempts by action type and outcome.",
	}, []string{"type", "outcome"})
	attemptDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "eventra_action_attempt_duration_seconds",
		Help:    "Time spent running one action attempt, by action type.",
		Buckets: []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30},
	}, []string{"type"})
)
