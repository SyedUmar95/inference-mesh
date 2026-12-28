package metrics

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Metrics struct {
	Registry *prometheus.Registry

	HTTPRequestsTotal         *prometheus.CounterVec
	HTTPRequestDuration       *prometheus.HistogramVec
	HTTPRequestsInFlight      prometheus.Gauge
	InferenceRequestsTotal    *prometheus.CounterVec
	InferenceRequestDuration  *prometheus.HistogramVec
	InferenceRequestsInFlight prometheus.Gauge
	InferenceTimeoutsTotal    *prometheus.CounterVec
}

func New() *Metrics {
	registry := prometheus.NewRegistry()

	m := &Metrics{
		Registry: registry,

		HTTPRequestsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "inference_mesh_http_requests_total",
				Help: "Total number of HTTP requests handled by InferenceMesh.",
			},
			[]string{"method", "route", "status"},
		),

		HTTPRequestDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "inference_mesh_http_request_duration_seconds",
				Help:    "HTTP request duration in seconds.",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"method", "route"},
		),

		HTTPRequestsInFlight: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Name: "inference_mesh_http_requests_in_flight",
				Help: "Number of HTTP requests currently being processed.",
			},
		),
		InferenceRequestsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "inference_mesh_inference_requests_total",
				Help: "Total number of inference requests by mode and outcome.",
			},
			[]string{"mode", "status"},
		),

		InferenceRequestDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "inference_mesh_inference_request_duration_seconds",
				Help:    "Inference request duration in seconds.",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"mode"},
		),

		InferenceRequestsInFlight: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Name: "inference_mesh_inference_requests_in_flight",
				Help: "Number of inference requests currently being processed.",
			},
		),

		InferenceTimeoutsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "inference_mesh_inference_timeouts_total",
				Help: "Total number of inference request timeouts.",
			},
			[]string{"mode"},
		),
	}

	registry.MustRegister(
		m.HTTPRequestsTotal,
		m.HTTPRequestDuration,
		m.HTTPRequestsInFlight,
		m.InferenceRequestsTotal,
		m.InferenceRequestDuration,
		m.InferenceRequestsInFlight,
		m.InferenceTimeoutsTotal,
	)

	return m
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(
		m.Registry,
		promhttp.HandlerOpts{},
	)
}
