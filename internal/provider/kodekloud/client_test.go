package kodekloud

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/SyedUmar95/inference-mesh/internal/provider"
)

func TestGenerate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Errorf("expected POST, got %s", r.Method)
			}

			if r.URL.Path != "/v1/chat/completions" {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}

			if r.Header.Get("Authorization") != "Bearer test-key" {
				t.Error("missing or incorrect authorization header")
			}

			var request chatCompletionRequest

			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Fatalf("decode request: %v", err)
			}

			if request.Model != "gpt-5.4" {
				t.Errorf("unexpected model: %s", request.Model)
			}

			w.Header().Set("Content-Type", "application/json")

			_, _ = w.Write([]byte(`{
                "id": "test-response",
                "model": "gpt-5.4",
                "choices": [{
                    "message": {
                        "role": "assistant",
                        "content": "KodeKloud inference works"
                    },
                    "finish_reason": "stop"
                }],
                "usage": {
                    "prompt_tokens": 15,
                    "completion_tokens": 8
                }
            }`))
		},
	))
	defer server.Close()

	client := New("test-key")
	client.baseURL = server.URL + "/v1"
	client.httpClient = server.Client()

	response, err := client.Generate(
		context.Background(),
		provider.GenerateRequest{
			Model: "gpt-5.4",
			Messages: []provider.Message{
				{Role: "user", Content: "Hello"},
			},
		},
	)

	if err != nil {
		t.Fatalf("Generate() error: %v", err)
	}

	if response.Content != "KodeKloud inference works" {
		t.Errorf("unexpected content: %s", response.Content)
	}

	if response.Provider != "kodekloud" {
		t.Errorf("unexpected provider: %s", response.Provider)
	}

	if response.InputTokens != 15 || response.OutputTokens != 8 {
		t.Error("unexpected token usage")
	}
}

func TestClassifyHTTPError(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		want       error
	}{
		{"unauthorized", http.StatusUnauthorized, provider.ErrProviderAuthentication},
		{"forbidden", http.StatusForbidden, provider.ErrProviderAuthentication},
		{"rate limited", http.StatusTooManyRequests, provider.ErrRateLimited},
		{"server error", http.StatusInternalServerError, provider.ErrUnavailable},
		{"bad gateway", http.StatusBadGateway, provider.ErrUnavailable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := classifyHTTPError(tt.statusCode)

			if !errors.Is(err, tt.want) {
				t.Fatalf("expected %v, got %v", tt.want, err)
			}
		})
	}
}
