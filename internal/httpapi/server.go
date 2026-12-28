package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/SyedUmar95/inference-mesh/internal/model"
	"github.com/SyedUmar95/inference-mesh/internal/provider"
	"github.com/SyedUmar95/inference-mesh/internal/router"

	appmetrics "github.com/SyedUmar95/inference-mesh/internal/metrics"
)

type Server struct {
	logger           *slog.Logger
	inferenceRouter  *router.Router
	inferenceTimeout time.Duration
	metrics          *appmetrics.Metrics
}

func NewServer(
	logger *slog.Logger,
	inferenceRouter *router.Router,
	inferenceTimeout time.Duration,
	metrics *appmetrics.Metrics,
) http.Handler {
	s := &Server{
		logger:           logger,
		inferenceRouter:  inferenceRouter,
		inferenceTimeout: inferenceTimeout,
		metrics:          metrics,
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /readyz", s.ready)
	mux.HandleFunc("POST /v1/chat/completions", s.chatCompletions)
	mux.Handle("GET /metrics", metrics.Handler())

	return s.requestID(s.logging(mux))
}

type chatCompletionRequest struct {
	Model       string             `json:"model"`
	Messages    []provider.Message `json:"messages"`
	MaxTokens   int                `json:"max_tokens,omitempty"`
	Temperature float64            `json:"temperature,omitempty"`
	Stream      bool               `json:"stream,omitempty"`
}

type chatCompletionResponse struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	Model   string `json:"model"`
	Choices []struct {
		Index   int `json:"index"`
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

type apiError struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    string `json:"code"`
	} `json:"error"`
}

type chatCompletionChunk struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	Model   string `json:"model"`
	Choices []struct {
		Index int `json:"index"`
		Delta struct {
			Role    string `json:"role,omitempty"`
			Content string `json:"content,omitempty"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
}

func newChatCompletionChunk(
	id string,
	created int64,
	model string,
	role string,
	content string,
	finishReason *string,
) chatCompletionChunk {
	chunk := chatCompletionChunk{
		ID:      id,
		Object:  "chat.completion.chunk",
		Created: created,
		Model:   model,
	}

	chunk.Choices = make(
		[]struct {
			Index int `json:"index"`
			Delta struct {
				Role    string `json:"role,omitempty"`
				Content string `json:"content,omitempty"`
			} `json:"delta"`
			FinishReason *string `json:"finish_reason"`
		},
		1,
	)

	chunk.Choices[0].Index = 0
	chunk.Choices[0].Delta.Role = role
	chunk.Choices[0].Delta.Content = content
	chunk.Choices[0].FinishReason = finishReason

	return chunk
}

func (s *Server) chatCompletions(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var request chatCompletionRequest

	decoder := json.NewDecoder(r.Body)

	if err := decoder.Decode(&request); err != nil {
		var maxBytesErr *http.MaxBytesError

		if errors.As(err, &maxBytesErr) {
			writeAPIError(
				w,
				http.StatusRequestEntityTooLarge,
				"invalid_request_error",
				"request_too_large",
				"Request body exceeds the 1 MiB limit.",
			)
			return
		}

		writeAPIError(
			w,
			http.StatusBadRequest,
			"invalid_request_error",
			"invalid_json",
			"Request body must contain valid JSON.",
		)
		return
	}

	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeAPIError(
			w,
			http.StatusBadRequest,
			"invalid_request_error",
			"invalid_json",
			"Request body must contain exactly one JSON object.",
		)
		return
	}

	if err := validateChatRequest(request); err != nil {
		writeAPIError(
			w,
			http.StatusBadRequest,
			"invalid_request_error",
			"invalid_request",
			err.Error(),
		)
		return
	}

	inferenceCtx, cancel := context.WithTimeout(
		r.Context(),
		s.inferenceTimeout,
	)
	defer cancel()

	if request.Stream {
		s.streamChatCompletions(
			w,
			r,
			inferenceCtx,
			generateRequestFromChatRequest(request),
		)
		return
	}

	generateRequest := generateRequestFromChatRequest(request)

	inferenceStart := time.Now()
	inferenceStatus := "success"

	s.metrics.InferenceRequestsInFlight.Inc()

	defer func() {
		s.observeInference(
			"sync",
			inferenceStatus,
			inferenceStart,
		)
	}()

	result, err := s.inferenceRouter.Generate(
		inferenceCtx,
		generateRequest,
	)
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded),
			errors.Is(err, provider.ErrTimeout):
			inferenceStatus = "timeout"

		case errors.Is(err, context.Canceled):
			inferenceStatus = "cancelled"

		default:
			inferenceStatus = "error"
		}
		if errors.Is(err, context.Canceled) {
			return
		}

		status, errorType, code, message := mapInferenceError(err)

		s.logger.Error(
			"inference request failed",
			"request_id", r.Header.Get("X-Request-ID"),
			"model", request.Model,
			"status", status,
			"internal_error", err.Error(),
		)

		writeAPIError(w, status, errorType, code, message)
		return
	}

	response := chatCompletionResponse{
		ID:      result.ID,
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   result.Model,
	}

	if response.ID == "" {
		response.ID = "chatcmpl-" + r.Header.Get("X-Request-ID")
	}

	response.Choices = make(
		[]struct {
			Index   int `json:"index"`
			Message struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		},
		1,
	)

	response.Choices[0].Index = 0
	response.Choices[0].Message.Role = "assistant"
	response.Choices[0].Message.Content = result.Content
	response.Choices[0].FinishReason = "stop"

	response.Usage.PromptTokens = result.InputTokens
	response.Usage.CompletionTokens = result.OutputTokens
	response.Usage.TotalTokens = result.InputTokens + result.OutputTokens

	writeJSON(w, http.StatusOK, response)
}

func generateRequestFromChatRequest(
	request chatCompletionRequest,
) provider.GenerateRequest {
	return provider.GenerateRequest{
		Model:       request.Model,
		Messages:    request.Messages,
		MaxTokens:   request.MaxTokens,
		Temperature: request.Temperature,
	}
}

func validateChatRequest(request chatCompletionRequest) error {
	if request.Model == "" {
		return errors.New("model is required")
	}

	if len(request.Messages) == 0 {
		return errors.New("at least one message is required")
	}

	if request.MaxTokens < 0 {
		return errors.New("max_tokens cannot be negative")
	}

	if request.Temperature < 0 || request.Temperature > 2 {
		return errors.New("temperature must be between 0 and 2")
	}

	for _, message := range request.Messages {
		switch message.Role {
		case "system", "developer", "user", "assistant":
		default:
			return errors.New("message role must be system, developer, user or assistant")
		}

		if message.Content == "" {
			return errors.New("message content cannot be empty")
		}
	}

	return nil
}

func mapInferenceError(err error) (int, string, string, string) {
	switch {
	case errors.Is(err, provider.ErrInvalidRequest):
		return http.StatusBadRequest,
			"invalid_request_error",
			"invalid_request",
			"The inference request is invalid."

	case errors.Is(err, model.ErrModelNotFound),
		errors.Is(err, model.ErrModelDisabled):
		return http.StatusNotFound,
			"invalid_request_error",
			"model_not_found",
			"The requested model was not found or is disabled."

	case errors.Is(err, provider.ErrTimeout),
		errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout,
			"server_error",
			"provider_timeout",
			"The inference provider timed out."

	case errors.Is(err, provider.ErrUnavailable),
		errors.Is(err, model.ErrProviderNotFound):
		return http.StatusServiceUnavailable,
			"server_error",
			"provider_unavailable",
			"The inference provider is currently unavailable."

	case errors.Is(err, provider.ErrUnsupported):
		return http.StatusNotImplemented,
			"unsupported_operation",
			"unsupported_capability",
			"The requested inference capability is not supported."

	case errors.Is(err, provider.ErrProviderAuthentication):
		return http.StatusBadGateway, "server_error", "provider_authentication_failed",
			"The inference provider could not authenticate the gateway."

	case errors.Is(err, provider.ErrRateLimited):
		return http.StatusTooManyRequests, "rate_limit_error", "provider_rate_limited",
			"The inference provider is temporarily rate limited."

	default:
		return http.StatusBadGateway,
			"server_error",
			"provider_error",
			"The inference provider returned an error."
	}
}

func writeAPIError(
	w http.ResponseWriter,
	status int,
	errorType string,
	code string,
	message string,
) {
	response := apiError{}
	response.Error.Message = message
	response.Error.Type = errorType
	response.Error.Code = code

	writeJSON(w, status, response)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "healthy",
		"service": "inference-mesh",
	})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ready",
	})
}

func (s *Server) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := uuid.NewString()

		w.Header().Set("X-Request-ID", id)
		r.Header.Set("X-Request-ID", id)

		next.ServeHTTP(w, r)
	})
}

func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		route := routeLabel(r)

		// Do not instrument the Prometheus scrape itself.
		trackMetrics := route != "/metrics"

		if trackMetrics {
			s.metrics.HTTPRequestsInFlight.Inc()
			defer s.metrics.HTTPRequestsInFlight.Dec()
		}

		recorder := &statusWriter{
			ResponseWriter: w,
			status:         http.StatusOK,
		}

		next.ServeHTTP(recorder, r)

		duration := time.Since(start)

		if trackMetrics {
			s.metrics.HTTPRequestsTotal.WithLabelValues(
				r.Method,
				route,
				strconv.Itoa(recorder.status),
			).Inc()

			s.metrics.HTTPRequestDuration.WithLabelValues(
				r.Method,
				route,
			).Observe(duration.Seconds())
		}

		s.logger.Info("http request",
			"request_id", r.Header.Get("X-Request-ID"),
			"method", r.Method,
			"path", r.URL.Path,
			"status", recorder.status,
			"bytes_written", recorder.bytesWritten,
			"duration_ms", duration.Milliseconds(),
		)
	})
}

func routeLabel(r *http.Request) string {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/healthz":
		return "/healthz"

	case r.Method == http.MethodGet && r.URL.Path == "/readyz":
		return "/readyz"

	case r.Method == http.MethodGet && r.URL.Path == "/metrics":
		return "/metrics"

	case r.Method == http.MethodPost &&
		r.URL.Path == "/v1/chat/completions":
		return "/v1/chat/completions"

	default:
		return "unmatched"
	}
}

type statusWriter struct {
	http.ResponseWriter
	status       int
	bytesWritten int
	wroteHeader  bool
}

func (w *statusWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}

	w.wroteHeader = true
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(data []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}

	n, err := w.ResponseWriter.Write(data)
	w.bytesWritten += n
	return n, err
}

func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *statusWriter) Flush() {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}

	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func (s *Server) streamChatCompletions(
	w http.ResponseWriter,
	r *http.Request,
	inferenceCtx context.Context,
	request provider.GenerateRequest,
) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAPIError(
			w,
			http.StatusInternalServerError,
			"server_error",
			"streaming_unavailable",
			"HTTP streaming is unavailable.",
		)
		return
	}
	inferenceStart := time.Now()
	inferenceStatus := "success"

	s.metrics.InferenceRequestsInFlight.Inc()

	defer func() {
		s.observeInference(
			"stream",
			inferenceStatus,
			inferenceStart,
		)
	}()

	requestID := r.Header.Get("X-Request-ID")
	completionID := "chatcmpl-" + requestID
	created := time.Now().Unix()

	started := false
	var writeErr error

	writeChunk := func(chunk chatCompletionChunk) error {
		if !started {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Connection", "keep-alive")
			w.Header().Set("X-Accel-Buffering", "no")
			w.WriteHeader(http.StatusOK)
			started = true
		}

		payload, err := json.Marshal(chunk)
		if err != nil {
			return err
		}

		if _, err := w.Write([]byte("data: ")); err != nil {
			return err
		}

		if _, err := w.Write(payload); err != nil {
			return err
		}

		if _, err := w.Write([]byte("\n\n")); err != nil {
			return err
		}

		flusher.Flush()
		return nil
	}

	// Send the assistant role with the first content chunk.
	err := s.inferenceRouter.Stream(
		inferenceCtx,
		request,
		func(content provider.StreamChunk) error {
			if err := inferenceCtx.Err(); err != nil {
				return err
			}

			if !started {
				roleChunk := newChatCompletionChunk(
					completionID,
					created,
					request.Model,
					"assistant",
					"",
					nil,
				)

				if err := writeChunk(roleChunk); err != nil {
					writeErr = err
					return err
				}
			}

			contentChunk := newChatCompletionChunk(
				completionID,
				created,
				request.Model,
				"",
				content.Content,
				nil,
			)

			if err := writeChunk(contentChunk); err != nil {
				writeErr = err
				return err
			}

			return nil
		},
	)

	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded),
			errors.Is(err, provider.ErrTimeout):
			inferenceStatus = "timeout"

		case errors.Is(err, context.Canceled),
			errors.Is(r.Context().Err(), context.Canceled):
			inferenceStatus = "cancelled"

		default:
			inferenceStatus = "error"
		}

		// A failed client connection cannot receive another event.
		if writeErr != nil {
			if errors.Is(r.Context().Err(), context.Canceled) {
				inferenceStatus = "cancelled"
			}
			return
		}

		status, errorType, code, message := mapInferenceError(err)

		s.logger.Error(
			"streaming inference request failed",
			"request_id", requestID,
			"model", request.Model,
			"status", status,
			"internal_error", err.Error(),
		)

		if !started {
			writeAPIError(w, status, errorType, code, message)
			return
		}

		// HTTP headers are already committed. Report the failure as SSE.
		response := apiError{}
		response.Error.Message = message
		response.Error.Type = errorType
		response.Error.Code = code

		payload, marshalErr := json.Marshal(response)
		if marshalErr == nil {
			_, _ = w.Write([]byte("data: "))
			_, _ = w.Write(payload)
			_, _ = w.Write([]byte("\n\n"))
			flusher.Flush()
		}

		return
	}

	// Empty successful streams still need the assistant role.
	if !started {
		roleChunk := newChatCompletionChunk(
			completionID,
			created,
			request.Model,
			"assistant",
			"",
			nil,
		)

		if err := writeChunk(roleChunk); err != nil {
			inferenceStatus = "error"
			if errors.Is(r.Context().Err(), context.Canceled) {
				inferenceStatus = "cancelled"
			}
			return
		}
	}

	finishReason := "stop"

	finishChunk := newChatCompletionChunk(
		completionID,
		created,
		request.Model,
		"",
		"",
		&finishReason,
	)

	if err := writeChunk(finishChunk); err != nil {
		inferenceStatus = "error"
		if errors.Is(r.Context().Err(), context.Canceled) {
			inferenceStatus = "cancelled"
		}
		return
	}

	if _, err := w.Write([]byte("data: [DONE]\n\n")); err != nil {
		inferenceStatus = "error"
		if errors.Is(r.Context().Err(), context.Canceled) {
			inferenceStatus = "cancelled"
		}
		return
	}

	flusher.Flush()
}

func (s *Server) observeInference(
	mode string,
	status string,
	start time.Time,
) {
	s.metrics.InferenceRequestsInFlight.Dec()

	s.metrics.InferenceRequestDuration.
		WithLabelValues(mode).
		Observe(time.Since(start).Seconds())

	s.metrics.InferenceRequestsTotal.
		WithLabelValues(mode, status).
		Inc()

	if status == "timeout" {
		s.metrics.InferenceTimeoutsTotal.
			WithLabelValues(mode).
			Inc()
	}
}
