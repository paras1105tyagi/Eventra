package retention

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var deletedTotal = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "eventra_retention_deleted_total",
	Help: "Rows deleted by the retention job, by kind.",
}, []string{"kind"})
