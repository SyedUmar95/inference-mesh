package mock

import (
	"context"
	"errors"
	"testing"

	"github.com/SyedUmar95/inference-mesh/internal/provider"
)

func TestGenerateReturnsMockResponse(t *testing.T) {
	mockProvider := New("local-mock")

	request := provider.GenerateRequest{
		Model: "mock-chat",
		Messages: []provider.Message{
			{
				Role:    "user",
				Content: "Explain Kubernetes",
			},
		},
	}

	response, err := mockProvider.Generate(context.Background(), request)
	if err != nil {
		t.Fatalf("Generate() returned error: %v", err)
	}

	if response.Provider != "local-mock" {
		t.Errorf("expected provider local-mock, got %q", response.Provider)
	}

	if response.Model != "mock-chat" {
		t.Errorf("expected model mock-chat, got %q", response.Model)
	}

	if response.Content == "" {
		t.Error("expected non-empty response content")
	}

	if response.InputTokens <= 0 || response.OutputTokens <= 0 {
		t.Error("expected positive token counts")
	}
}

func TestGenerateRejectsInvalidRequest(t *testing.T) {
	mockProvider := New("local-mock")

	_, err := mockProvider.Generate(
		context.Background(),
		provider.GenerateRequest{},
	)

	if !errors.Is(err, provider.ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest, got %v", err)
	}
}

func TestGenerateRespectsCancellation(t *testing.T) {
	mockProvider := New("local-mock")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := mockProvider.Generate(ctx, provider.GenerateRequest{
		Model: "mock-chat",
		Messages: []provider.Message{
			{Role: "user", Content: "Hello"},
		},
	})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
