package events

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var ingestedTotal = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "eventra_events_ingested_total",
	Help: "Events accepted by the ingest API: created, or duplicate of an earlier idempotency key.",
}, []string{"result"})
