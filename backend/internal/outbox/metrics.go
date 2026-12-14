package outbox

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var publishedTotal = promauto.NewCounter(prometheus.CounterOpts{
	Name: "eventra_outbox_published_total",
	Help: "Outbox rows published to RabbitMQ.",
})
