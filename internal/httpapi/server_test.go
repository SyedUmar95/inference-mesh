package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SyedUmar95/inference-mesh/internal/metrics"
	"github.com/SyedUmar95/inference-mesh/internal/model"
	"github.com/SyedUmar95/inference-mesh/internal/provider"
	"github.com/SyedUmar95/inference-mesh/internal/router"
)

type fakeProvider struct {
	request      provider.GenerateRequest
	response     provider.GenerateResponse
	err          error
	streamChunks []string
	streamErr    error
}

func (f *fakeProvider) Name() string {
	return "kodekloud"
}

func (f *fakeProvider) Generate(
	ctx context.Context,
	request provider.GenerateRequest,
) (provider.GenerateResponse, error) {
	f.request = request

	if err := ctx.Err(); err != nil {
		return provider.GenerateResponse{}, err
	}

	if f.err != nil {
		return provider.GenerateResponse{}, f.err
	}

	return f.response, nil
}

func (f *fakeProvider) Stream(
	ctx context.Context,
	request provider.GenerateRequest,
	handler provider.StreamHandler,
) error {
	f.request = request

	if err := ctx.Err(); err != nil {
		return err
	}

	for _, content := range f.streamChunks {
		if err := ctx.Err(); err != nil {
			return err
		}

		if err := handler(provider.StreamChunk{
			Content: content,
		}); err != nil {
			return err
		}
	}

	return f.streamErr
}

type blockingProvider struct {
	started    chan struct{}
	result     chan error
	firstChunk bool
}

func (p *blockingProvider) Name() string {
	return "kodekloud"
}

func (p *blockingProvider) Generate(
	ctx context.Context,
	request provider.GenerateRequest,
) (provider.GenerateResponse, error) {
	close(p.started)

	<-ctx.Done()
	p.result <- ctx.Err()

	return provider.GenerateResponse{}, ctx.Err()
}

func (p *blockingProvider) Stream(
	ctx context.Context,
	request provider.GenerateRequest,
	handler provider.StreamHandler,
) error {
	close(p.started)

	if p.firstChunk {
		if err := handler(provider.StreamChunk{
			Content: "first chunk",
		}); err != nil {
			p.result <- err
			return err
		}
	}

	<-ctx.Done()
	p.result <- ctx.Err()

	return ctx.Err()
}

func newTestServer(t *testing.T, p provider.Provider) http.Handler {
	t.Helper()
	return newTestServerWithTimeout(t, p, time.Minute)
}

func newTestServerWithTimeout(
	t *testing.T,
	p provider.Provider,
	timeout time.Duration,
) http.Handler {
	t.Helper()

	handler, _ := newTestServerWithTimeoutAndMetrics(t, p, timeout)
	return handler
}

func newTestServerWithTimeoutAndMetrics(
	t *testing.T,
	p provider.Provider,
	timeout time.Duration,
) (http.Handler, *metrics.Metrics) {
	t.Helper()

	registry := model.NewRegistry()

	if err := registry.RegisterProvider(p); err != nil {
		t.Fatalf("register provider: %v", err)
	}

	if err := registry.RegisterModel(model.Definition{
		ID:              "kodekloud-gpt",
		ProviderName:    "kodekloud",
		ProviderModelID: "gpt-5.4",
		Enabled:         true,
	}); err != nil {
		t.Fatalf("register model: %v", err)
	}

	inferenceRouter := router.New(registry)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	gatewayMetrics := metrics.New()

	handler := NewServer(logger, inferenceRouter, timeout, gatewayMetrics)

	return handler, gatewayMetrics
}

func TestChatCompletionsInferenceTimeout(t *testing.T) {
	mock := &blockingProvider{
		started: make(chan struct{}),
		result:  make(chan error, 1),
	}

	handler, gatewayMetrics := newTestServerWithTimeoutAndMetrics(
		t,
		mock,
		50*time.Millisecond,
	)

	body := `{
        "model": "kodekloud-gpt",
        "messages": [
            {
                "role": "user",
                "content": "Explain Kubernetes"
            }
        ]
    }`

	request := httptest.NewRequest(
		http.MethodPost,
		"/v1/chat/completions",
		strings.NewReader(body),
	)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusGatewayTimeout {
		t.Fatalf(
			"expected 504, got %d: %s",
			recorder.Code,
			recorder.Body.String(),
		)
	}

	if err := <-mock.result; err != context.DeadlineExceeded {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
	assertInferenceMetrics(
		t,
		gatewayMetrics,
		"sync",
		"timeout",
		"1",
		"1",
	)
}

func TestHTTPMetrics(t *testing.T) {
	mock := &fakeProvider{
		response: provider.GenerateResponse{
			ID:      "chatcmpl-test",
			Model:   "kodekloud-gpt",
			Content: "Hello",
		},
	}

	handler, _ := newTestServerWithTimeoutAndMetrics(
		t,
		mock,
		time.Minute,
	)

	// Generate one successful HTTP request.
	request := httptest.NewRequest(
		http.MethodGet,
		"/healthz",
		nil,
	)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", recorder.Code)
	}

	// Scrape Prometheus metrics.
	metricsRequest := httptest.NewRequest(
		http.MethodGet,
		"/metrics",
		nil,
	)

	metricsRecorder := httptest.NewRecorder()
	handler.ServeHTTP(metricsRecorder, metricsRequest)

	if metricsRecorder.Code != http.StatusOK {
		t.Fatalf(
			"expected metrics status 200, got %d",
			metricsRecorder.Code,
		)
	}

	output := metricsRecorder.Body.String()

	expectedMetrics := []string{
		`inference_mesh_http_requests_total{method="GET",route="/healthz",status="200"} 1`,
		`inference_mesh_http_request_duration_seconds_count{method="GET",route="/healthz"} 1`,
		`inference_mesh_http_requests_in_flight 0`,
	}

	for _, expected := range expectedMetrics {
		if !strings.Contains(output, expected) {
			t.Errorf("metrics output missing %q", expected)
		}
	}

	// The metrics endpoint must not instrument its own scrape.
	if strings.Contains(output, `route="/metrics"`) {
		t.Error("metrics endpoint should not instrument its own scrape")
	}
}

func TestStreamingInferenceTimeoutBeforeFirstChunk(t *testing.T) {
	mock := &blockingProvider{
		started: make(chan struct{}),
		result:  make(chan error, 1),
	}

	handler, gatewayMetrics := newTestServerWithTimeoutAndMetrics(
		t,
		mock,
		50*time.Millisecond,
	)

	body := `{
        "model": "kodekloud-gpt",
        "messages": [
            {
                "role": "user",
                "content": "Explain Kubernetes"
            }
        ],
        "stream": true
    }`

	request := httptest.NewRequest(
		http.MethodPost,
		"/v1/chat/completions",
		strings.NewReader(body),
	)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusGatewayTimeout {
		t.Fatalf(
			"expected 504, got %d: %s",
			recorder.Code,
			recorder.Body.String(),
		)
	}

	if got := recorder.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("expected JSON content type, got %s", got)
	}

	if err := <-mock.result; err != context.DeadlineExceeded {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
	assertInferenceMetrics(
		t,
		gatewayMetrics,
		"stream",
		"timeout",
		"1",
		"1",
	)
}

func TestStreamingInferenceTimeoutAfterFirstChunk(t *testing.T) {
	mock := &blockingProvider{
		started:    make(chan struct{}),
		result:     make(chan error, 1),
		firstChunk: true,
	}

	handler, gatewayMetrics := newTestServerWithTimeoutAndMetrics(
		t,
		mock,
		50*time.Millisecond,
	)

	body := `{
        "model": "kodekloud-gpt",
        "messages": [
            {
                "role": "user",
                "content": "Explain Kubernetes"
            }
        ],
        "stream": true
    }`

	request := httptest.NewRequest(
		http.MethodPost,
		"/v1/chat/completions",
		strings.NewReader(body),
	)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200 after SSE started, got %d", recorder.Code)
	}

	responseBody := recorder.Body.String()

	if !strings.Contains(responseBody, `"content":"first chunk"`) {
		t.Fatal("expected first chunk in SSE response")
	}

	if !strings.Contains(responseBody, `"code":"provider_timeout"`) {
		t.Fatalf("expected timeout SSE error, got: %s", responseBody)
	}

	if err := <-mock.result; err != context.DeadlineExceeded {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
	assertInferenceMetrics(
		t,
		gatewayMetrics,
		"stream",
		"timeout",
		"1",
		"1",
	)
}

func TestChatCompletionsClientCancellation(t *testing.T) {
	mock := &blockingProvider{
		started: make(chan struct{}),
		result:  make(chan error, 1),
	}

	handler, gatewayMetrics := newTestServerWithTimeoutAndMetrics(
		t,
		mock,
		time.Minute,
	)

	body := `{
        "model": "kodekloud-gpt",
        "messages": [
            {
                "role": "user",
                "content": "Explain Kubernetes"
            }
        ]
    }`

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	request := httptest.NewRequest(
		http.MethodPost,
		"/v1/chat/completions",
		strings.NewReader(body),
	).WithContext(ctx)

	recorder := httptest.NewRecorder()
	done := make(chan struct{})

	go func() {
		defer close(done)
		handler.ServeHTTP(recorder, request)
	}()

	<-mock.started
	cancel()

	<-done

	if err := <-mock.result; err != context.Canceled {
		t.Fatalf("expected context canceled, got %v", err)
	}
	assertInferenceMetrics(
		t,
		gatewayMetrics,
		"sync",
		"cancelled",
		"1",
		"",
	)
}

func TestChatCompletions(t *testing.T) {
	mock := &fakeProvider{
		response: provider.GenerateResponse{
			ID:           "chatcmpl-test",
			Model:        "kodekloud-gpt",
			Provider:     "kodekloud",
			Content:      "Kubernetes orchestrates containerized applications.",
			InputTokens:  12,
			OutputTokens: 8,
		},
	}

	handler := newTestServer(t, mock)

	body := `{
		"model": "kodekloud-gpt",
		"messages": [
			{
				"role": "user",
				"content": "Explain Kubernetes in one sentence."
			}
		],
		"max_tokens": 100
	}`

	request := httptest.NewRequest(
		http.MethodPost,
		"/v1/chat/completions",
		strings.NewReader(body),
	)

	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf(
			"expected status %d, got %d: %s",
			http.StatusOK,
			recorder.Code,
			recorder.Body.String(),
		)
	}

	var response struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			TotalTokens      int `json:"total_tokens"`
		} `json:"usage"`
	}

	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if response.Model != "kodekloud-gpt" {
		t.Errorf("unexpected logical model: %s", response.Model)
	}

	if response.Object != "chat.completion" {
		t.Errorf("unexpected response object: %s", response.Object)
	}

	if len(response.Choices) != 1 {
		t.Fatalf("expected one choice, got %d", len(response.Choices))
	}

	if response.Choices[0].Message.Content !=
		"Kubernetes orchestrates containerized applications." {
		t.Errorf("unexpected response content")
	}

	if response.Usage.TotalTokens != 20 {
		t.Errorf("expected 20 total tokens, got %d", response.Usage.TotalTokens)
	}

	if mock.request.Model != "gpt-5.4" {
		t.Errorf(
			"expected provider model gpt-5.4, got %s",
			mock.request.Model,
		)
	}
}

func TestChatCompletionsUnknownModel(t *testing.T) {
	mock := &fakeProvider{}

	handler := newTestServer(t, mock)

	body := `{
		"model": "unknown-model",
		"messages": [
			{
				"role": "user",
				"content": "Hello"
			}
		]
	}`

	request := httptest.NewRequest(
		http.MethodPost,
		"/v1/chat/completions",
		strings.NewReader(body),
	)

	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf(
			"expected 404, got %d",
			recorder.Code,
		)
	}
}

func TestChatCompletionsStreaming(t *testing.T) {
	mock := &fakeProvider{
		streamChunks: []string{
			"Hello ",
			"from ",
			"InferenceMesh!",
		},
	}

	handler, gatewayMetrics := newTestServerWithTimeoutAndMetrics(
		t,
		mock,
		time.Minute,
	)

	body := `{
		"model": "kodekloud-gpt",
		"messages": [
			{
				"role": "user",
				"content": "Say hello"
			}
		],
		"stream": true
	}`

	request := httptest.NewRequest(
		http.MethodPost,
		"/v1/chat/completions",
		strings.NewReader(body),
	)

	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf(
			"expected status 200, got %d: %s",
			recorder.Code,
			recorder.Body.String(),
		)
	}

	if got := recorder.Header().Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("unexpected content type: %s", got)
	}

	responseBody := recorder.Body.String()

	expectedContent := []string{
		`"role":"assistant"`,
		`"content":"Hello "`,
		`"content":"from "`,
		`"content":"InferenceMesh!"`,
		`"finish_reason":"stop"`,
		"data: [DONE]",
	}

	for _, expected := range expectedContent {
		if !strings.Contains(responseBody, expected) {
			t.Errorf("stream response missing %q", expected)
		}
	}

	if mock.request.Model != "gpt-5.4" {
		t.Errorf(
			"expected provider model gpt-5.4, got %s",
			mock.request.Model,
		)
	}

	assertInferenceMetrics(
		t,
		gatewayMetrics,
		"stream",
		"success",
		"1",
		"",
	)
}

func TestChatCompletionsStreamingProviderErrorBeforeFirstChunk(t *testing.T) {
	mock := &fakeProvider{
		streamErr: provider.ErrUnavailable,
	}

	handler, gatewayMetrics := newTestServerWithTimeoutAndMetrics(
		t,
		mock,
		time.Minute,
	)

	body := `{
		"model": "kodekloud-gpt",
		"messages": [
			{
				"role": "user",
				"content": "Hello"
			}
		],
		"stream": true
	}`

	request := httptest.NewRequest(
		http.MethodPost,
		"/v1/chat/completions",
		strings.NewReader(body),
	)

	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf(
			"expected status 503, got %d: %s",
			recorder.Code,
			recorder.Body.String(),
		)
	}

	if got := recorder.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("expected JSON error response, got %s", got)
	}

	assertInferenceMetrics(
		t,
		gatewayMetrics,
		"stream",
		"error",
		"1",
		"",
	)
}

func TestMapInferenceError(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "provider authentication",
			err:        provider.ErrProviderAuthentication,
			wantStatus: http.StatusBadGateway,
			wantCode:   "provider_authentication_failed",
		},
		{
			name:       "provider rate limited",
			err:        provider.ErrRateLimited,
			wantStatus: http.StatusTooManyRequests,
			wantCode:   "provider_rate_limited",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, _, code, _ := mapInferenceError(tt.err)

			if status != tt.wantStatus {
				t.Errorf("expected status %d, got %d", tt.wantStatus, status)
			}
			if code != tt.wantCode {
				t.Errorf("expected code %q, got %q", tt.wantCode, code)
			}
		})
	}
}

func assertInferenceMetrics(
	t *testing.T,
	gatewayMetrics *metrics.Metrics,
	mode string,
	status string,
	expectedRequests string,
	expectedTimeouts string,
) {
	t.Helper()

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/metrics", nil)

	gatewayMetrics.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected metrics status 200, got %d", recorder.Code)
	}

	output := recorder.Body.String()

	expected := []string{
		`inference_mesh_inference_requests_total{mode="` + mode + `",status="` + status + `"} ` + expectedRequests,
		`inference_mesh_inference_request_duration_seconds_count{mode="` + mode + `"} ` + expectedRequests,
		`inference_mesh_inference_requests_in_flight 0`,
	}

	if expectedTimeouts != "" {
		expected = append(
			expected,
			`inference_mesh_inference_timeouts_total{mode="`+mode+`"} `+expectedTimeouts,
		)
	}

	for _, metric := range expected {
		if !strings.Contains(output, metric) {
			t.Errorf("metrics output missing %q", metric)
		}
	}
}
