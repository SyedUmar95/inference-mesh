package metrics

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewRegistersMetrics(t *testing.T) {
	m := New()

	if m.Registry == nil {
		t.Fatal("expected Prometheus registry")
	}

	if m.HTTPRequestsTotal == nil {
		t.Fatal("expected HTTP requests counter")
	}

	if m.HTTPRequestDuration == nil {
		t.Fatal("expected HTTP request duration histogram")
	}

	if m.HTTPRequestsInFlight == nil {
		t.Fatal("expected HTTP requests in-flight gauge")
	}

	if m.InferenceRequestsTotal == nil {
		t.Fatal("InferenceRequestsTotal should not be nil")
	}

	if m.InferenceRequestDuration == nil {
		t.Fatal("InferenceRequestDuration should not be nil")
	}

	if m.InferenceRequestsInFlight == nil {
		t.Fatal("InferenceRequestsInFlight should not be nil")
	}

	if m.InferenceTimeoutsTotal == nil {
		t.Fatal("InferenceTimeoutsTotal should not be nil")
	}
}

func TestMetricsHandlerExposesRegisteredMetrics(t *testing.T) {
	m := New()

	m.HTTPRequestsTotal.WithLabelValues(
		"POST",
		"/v1/chat/completions",
		"200",
	).Inc()

	m.HTTPRequestDuration.WithLabelValues(
		"POST",
		"/v1/chat/completions",
	).Observe(0.25)

	// Initialise inference metric vectors so they appear in exposition.
	m.InferenceRequestsTotal.
		WithLabelValues("sync", "success").
		Inc()

	m.InferenceRequestDuration.
		WithLabelValues("sync").
		Observe(0.25)

	m.InferenceRequestsInFlight.Set(0)

	m.InferenceTimeoutsTotal.
		WithLabelValues("sync").
		Inc()

	m.HTTPRequestsInFlight.Inc()

	request := httptest.NewRequest("GET", "/metrics", nil)
	recorder := httptest.NewRecorder()

	m.Handler().ServeHTTP(recorder, request)

	if recorder.Code != 200 {
		t.Fatalf("expected status 200, got %d", recorder.Code)
	}

	body := recorder.Body.String()

	expectedMetrics := []string{
		"inference_mesh_http_requests_total",
		"inference_mesh_http_request_duration_seconds",
		"inference_mesh_http_requests_in_flight",
		"inference_mesh_inference_requests_total",
		"inference_mesh_inference_request_duration_seconds",
		"inference_mesh_inference_requests_in_flight",
		"inference_mesh_inference_timeouts_total",
	}

	for _, metric := range expectedMetrics {
		if !strings.Contains(body, metric) {
			t.Errorf("expected metric %q in exposition output", metric)
		}
	}
}
