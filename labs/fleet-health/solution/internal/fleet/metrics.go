package fleet

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics holds a dedicated Prometheus registry and fleet health collectors.
type Metrics struct {
	registry       *prometheus.Registry
	clusterHealthy *prometheus.GaugeVec
	checkDuration  *prometheus.HistogramVec
	checksTotal    *prometheus.CounterVec
}

// NewMetrics constructs an isolated Prometheus registry with fleet collectors
// and the standard Go runtime collector.
func NewMetrics() *Metrics {
	reg := prometheus.NewRegistry()

	clusterHealthy := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "wren_fleet_cluster_healthy",
		Help: "Whether the target cluster API server is healthy (1) or unhealthy/timed out (0).",
	}, []string{"cluster"})

	checkDuration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "wren_fleet_cluster_check_duration_seconds",
		Help:    "Duration of per-cluster health checks in seconds.",
		Buckets: prometheus.DefBuckets,
	}, []string{"cluster"})

	checksTotal := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "wren_fleet_checks_total",
		Help: "Total number of cluster health checks completed, partitioned by cluster and result.",
	}, []string{"cluster", "result"})

	reg.MustRegister(
		collectors.NewGoCollector(),
		clusterHealthy,
		checkDuration,
		checksTotal,
	)

	return &Metrics{
		registry:       reg,
		clusterHealthy: clusterHealthy,
		checkDuration:  checkDuration,
		checksTotal:    checksTotal,
	}
}

// Record updates Prometheus metrics from a completed fleet check batch.
func (m *Metrics) Record(results []ClusterResult) {
	if m == nil {
		return
	}
	for _, r := range results {
		val := 0.0
		if r.Healthy {
			val = 1.0
		}
		m.clusterHealthy.WithLabelValues(r.Name).Set(val)
		m.checkDuration.WithLabelValues(r.Name).Observe(r.Duration.Seconds())
		m.checksTotal.WithLabelValues(r.Name, r.Status).Inc()
	}
}

// WriteTextFile writes Prometheus text exposition metrics atomically to path.
func (m *Metrics) WriteTextFile(path string) error {
	return prometheus.WriteToTextfile(path, m.registry)
}

// Handler returns an HTTP handler exposing the isolated Prometheus registry.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}
