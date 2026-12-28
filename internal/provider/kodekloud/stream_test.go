package kodekloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SyedUmar95/inference-mesh/internal/provider"
)

func newStreamingTestClient(server *httptest.Server) *Client {
	client := New("test-key")
	client.baseURL = server.URL + "/v1"
	client.streamClient = server.Client()
	return client
}

func TestStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Errorf("expected POST, got %s", r.Method)
			}
			if r.URL.Path != "/v1/chat/completions" {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}
			if r.Header.Get("Authorization") != "Bearer test-key" {
				t.Error("incorrect authorization header")
			}
			if r.Header.Get("Accept") != "text/event-stream" {
				t.Error("expected text/event-stream Accept header")
			}

			var request chatCompletionRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode request: %v", err)
			}
			if !request.Stream {
				t.Error("expected stream=true")
			}
			if request.Model != "gpt-5.4" {
				t.Errorf("unexpected model: %s", request.Model)
			}

			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)

			_, _ = fmt.Fprint(w,
				"data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n"+
					"data: {\"choices\":[{\"delta\":{\"content\":\"Hello \"}}]}\n\n"+
					"data: {\"choices\":[{\"delta\":{\"content\":\"from \"}}]}\n\n"+
					"data: {\"choices\":[{\"delta\":{\"content\":\"KodeKloud!\"}}]}\n\n"+
					"data: [DONE]\n\n",
			)
		},
	))
	defer server.Close()

	client := newStreamingTestClient(server)

	var chunks []string

	err := client.Stream(
		context.Background(),
		provider.GenerateRequest{
			Model: "gpt-5.4",
			Messages: []provider.Message{
				{Role: "user", Content: "Say hello"},
			},
		},
		func(chunk provider.StreamChunk) error {
			chunks = append(chunks, chunk.Content)
			return nil
		},
	)

	if err != nil {
		t.Fatalf("Stream() error: %v", err)
	}

	expected := []string{"Hello ", "from ", "KodeKloud!"}
	if !reflect.DeepEqual(chunks, expected) {
		t.Errorf("unexpected chunks: got %v, want %v", chunks, expected)
	}
}

func TestStreamRejectsAuthenticationFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		},
	))
	defer server.Close()

	client := newStreamingTestClient(server)

	err := client.Stream(
		context.Background(),
		provider.GenerateRequest{
			Model: "gpt-5.4",
			Messages: []provider.Message{
				{Role: "user", Content: "Hello"},
			},
		},
		func(provider.StreamChunk) error { return nil },
	)

	if err == nil || !strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("expected authentication error, got %v", err)
	}
}

func TestStreamPropagatesHandlerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w,
				"data: {\"choices\":[{\"delta\":{\"content\":\"Hello\"}}]}\n\n"+
					"data: [DONE]\n\n",
			)
		},
	))
	defer server.Close()

	client := newStreamingTestClient(server)
	expectedErr := errors.New("downstream write failed")

	err := client.Stream(
		context.Background(),
		provider.GenerateRequest{
			Model: "gpt-5.4",
			Messages: []provider.Message{
				{Role: "user", Content: "Hello"},
			},
		},
		func(provider.StreamChunk) error {
			return expectedErr
		},
	)

	if !errors.Is(err, expectedErr) {
		t.Fatalf("expected handler error %v, got %v", expectedErr, err)
	}
}

func TestStreamRejectsIncompleteUpstreamStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w,
				"data: {\"choices\":[{\"delta\":{\"content\":\"Incomplete\"}}]}\n\n",
			)
		},
	))
	defer server.Close()

	client := newStreamingTestClient(server)

	err := client.Stream(
		context.Background(),
		provider.GenerateRequest{
			Model: "gpt-5.4",
			Messages: []provider.Message{
				{Role: "user", Content: "Hello"},
			},
		},
		func(provider.StreamChunk) error { return nil },
	)

	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected unexpected EOF, got %v", err)
	}
}

func TestStreamCancelsUpstreamRequest(t *testing.T) {
	started := make(chan struct{})
	upstreamCanceled := make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)

			flusher, ok := w.(http.Flusher)
			if !ok {
				t.Error("response writer does not support flushing")
				return
			}

			// Ensure the client receives the response headers.
			flusher.Flush()
			close(started)

			// Simulate an upstream generation that remains active.
			<-r.Context().Done()
			close(upstreamCanceled)
		},
	))
	defer server.Close()

	client := newStreamingTestClient(server)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	result := make(chan error, 1)

	go func() {
		result <- client.Stream(
			ctx,
			provider.GenerateRequest{
				Model: "gpt-5.4",
				Messages: []provider.Message{
					{Role: "user", Content: "Generate a long response"},
				},
			},
			func(provider.StreamChunk) error {
				return nil
			},
		)
	}()

	// Wait until the upstream SSE response is established.
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("upstream streaming request did not start")
	}

	// Cancel the client request.
	cancel()

	// Verify that Stream returns promptly.
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Stream did not return after cancellation")
	}

	// Verify cancellation reached the upstream HTTP handler.
	select {
	case <-upstreamCanceled:
	case <-time.After(5 * time.Second):
		t.Fatal("upstream request was not cancelled")
	}
}
