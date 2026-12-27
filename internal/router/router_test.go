package router

import (
	"context"
	"errors"
	"testing"

	"github.com/SyedUmar95/inference-mesh/internal/model"
	"github.com/SyedUmar95/inference-mesh/internal/provider"
	"github.com/SyedUmar95/inference-mesh/internal/provider/mock"
)

func newTestRouter(t *testing.T) *Router {
	t.Helper()

	registry := model.NewRegistry()

	mockProvider := mock.New("local-mock")

	if err := registry.RegisterProvider(mockProvider); err != nil {
		t.Fatalf("RegisterProvider() error: %v", err)
	}

	if err := registry.RegisterModel(model.Definition{
		ID:              "fast-chat",
		ProviderName:    "local-mock",
		ProviderModelID: "mock-chat-v1",
		Capabilities:    []model.Capability{model.CapabilityChat},
		Enabled:         true,
	}); err != nil {
		t.Fatalf("RegisterModel() error: %v", err)
	}

	return New(registry)
}

func TestGenerateRoutesToRegisteredProvider(t *testing.T) {
	inferenceRouter := newTestRouter(t)

	response, err := inferenceRouter.Generate(
		context.Background(),
		provider.GenerateRequest{
			Model: "fast-chat",
			Messages: []provider.Message{
				{
					Role:    "user",
					Content: "Explain Kubernetes",
				},
			},
		},
	)

	if err != nil {
		t.Fatalf("Generate() error: %v", err)
	}

	if response.Model != "fast-chat" {
		t.Errorf("expected logical model fast-chat, got %q", response.Model)
	}

	if response.Provider != "local-mock" {
		t.Errorf("expected provider local-mock, got %q", response.Provider)
	}

	if response.Content == "" {
		t.Error("expected non-empty response content")
	}
}

func TestGenerateRejectsUnknownModel(t *testing.T) {
	inferenceRouter := newTestRouter(t)

	_, err := inferenceRouter.Generate(
		context.Background(),
		provider.GenerateRequest{
			Model: "unknown-model",
			Messages: []provider.Message{
				{Role: "user", Content: "Hello"},
			},
		},
	)

	if !errors.Is(err, model.ErrModelNotFound) {
		t.Fatalf("expected ErrModelNotFound, got %v", err)
	}
}

func TestGenerateRejectsMissingModel(t *testing.T) {
	inferenceRouter := newTestRouter(t)

	_, err := inferenceRouter.Generate(
		context.Background(),
		provider.GenerateRequest{
			Messages: []provider.Message{
				{Role: "user", Content: "Hello"},
			},
		},
	)

	if !errors.Is(err, provider.ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest, got %v", err)
	}
}

func TestGenerateRespectsCancellation(t *testing.T) {
	inferenceRouter := newTestRouter(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := inferenceRouter.Generate(
		ctx,
		provider.GenerateRequest{
			Model: "fast-chat",
			Messages: []provider.Message{
				{Role: "user", Content: "Hello"},
			},
		},
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
