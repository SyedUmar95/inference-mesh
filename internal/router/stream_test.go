package router

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/SyedUmar95/inference-mesh/internal/model"
	"github.com/SyedUmar95/inference-mesh/internal/provider"
)

type streamingTestProvider struct {
	requestedModel string
}

func (p *streamingTestProvider) Name() string {
	return "stream-test"
}

func (p *streamingTestProvider) Generate(
	ctx context.Context,
	request provider.GenerateRequest,
) (provider.GenerateResponse, error) {
	return provider.GenerateResponse{}, errors.New("Generate should not be called")
}

func (p *streamingTestProvider) Stream(
	ctx context.Context,
	request provider.GenerateRequest,
	handler provider.StreamHandler,
) error {
	p.requestedModel = request.Model

	if err := handler(provider.StreamChunk{Content: "Hello "}); err != nil {
		return err
	}

	return handler(provider.StreamChunk{Content: "world"})
}

type nonStreamingTestProvider struct{}

func (p *nonStreamingTestProvider) Name() string {
	return "non-stream-test"
}

func (p *nonStreamingTestProvider) Generate(
	ctx context.Context,
	request provider.GenerateRequest,
) (provider.GenerateResponse, error) {
	return provider.GenerateResponse{}, nil
}

func TestRouterStream(t *testing.T) {
	registry := model.NewRegistry()
	selectedProvider := &streamingTestProvider{}

	if err := registry.RegisterProvider(selectedProvider); err != nil {
		t.Fatal(err)
	}

	if err := registry.RegisterModel(model.Definition{
		ID:              "logical-model",
		ProviderName:    "stream-test",
		ProviderModelID: "provider-model-v1",
		Enabled:         true,
	}); err != nil {
		t.Fatal(err)
	}

	inferenceRouter := New(registry)

	request := provider.GenerateRequest{
		Model: "logical-model",
		Messages: []provider.Message{
			{Role: "user", Content: "Say hello"},
		},
	}

	var output strings.Builder

	err := inferenceRouter.Stream(
		context.Background(),
		request,
		func(chunk provider.StreamChunk) error {
			output.WriteString(chunk.Content)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("Stream() returned error: %v", err)
	}

	if got, want := output.String(), "Hello world"; got != want {
		t.Fatalf("stream output = %q, want %q", got, want)
	}

	if got, want := selectedProvider.requestedModel, "provider-model-v1"; got != want {
		t.Fatalf("provider model = %q, want %q", got, want)
	}
}

func TestRouterStreamUnsupportedProvider(t *testing.T) {
	registry := model.NewRegistry()

	if err := registry.RegisterProvider(&nonStreamingTestProvider{}); err != nil {
		t.Fatal(err)
	}

	if err := registry.RegisterModel(model.Definition{
		ID:              "logical-model",
		ProviderName:    "non-stream-test",
		ProviderModelID: "provider-model-v1",
		Enabled:         true,
	}); err != nil {
		t.Fatal(err)
	}

	inferenceRouter := New(registry)

	err := inferenceRouter.Stream(
		context.Background(),
		provider.GenerateRequest{
			Model: "logical-model",
			Messages: []provider.Message{
				{Role: "user", Content: "Hello"},
			},
		},
		func(provider.StreamChunk) error {
			return nil
		},
	)

	if !errors.Is(err, provider.ErrUnsupported) {
		t.Fatalf("error = %v, want %v", err, provider.ErrUnsupported)
	}
}

func TestRouterStreamRejectsInvalidRequest(t *testing.T) {
	registry := model.NewRegistry()
	inferenceRouter := New(registry)

	err := inferenceRouter.Stream(
		context.Background(),
		provider.GenerateRequest{},
		func(provider.StreamChunk) error {
			return nil
		},
	)

	if !errors.Is(err, provider.ErrInvalidRequest) {
		t.Fatalf("error = %v, want %v", err, provider.ErrInvalidRequest)
	}
}
