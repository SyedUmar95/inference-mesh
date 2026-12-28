package mock

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/SyedUmar95/inference-mesh/internal/provider"
)

func TestStream(t *testing.T) {
	p := New("mock")

	request := provider.GenerateRequest{
		Model: "mock-model",
		Messages: []provider.Message{
			{Role: "user", Content: "Explain SSE"},
		},
	}

	var output strings.Builder

	err := p.Stream(context.Background(), request, func(chunk provider.StreamChunk) error {
		output.WriteString(chunk.Content)
		return nil
	})

	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}

	expected := "Mock response to: Explain SSE"
	if output.String() != expected {
		t.Fatalf("output = %q, want %q", output.String(), expected)
	}
}

func TestStreamPropagatesHandlerError(t *testing.T) {
	p := New("mock")
	expectedErr := errors.New("client disconnected")

	request := provider.GenerateRequest{
		Model: "mock-model",
		Messages: []provider.Message{
			{Role: "user", Content: "Hello"},
		},
	}

	err := p.Stream(context.Background(), request, func(provider.StreamChunk) error {
		return expectedErr
	})

	if !errors.Is(err, expectedErr) {
		t.Fatalf("error = %v, want %v", err, expectedErr)
	}
}

func TestStreamRejectsInvalidRequest(t *testing.T) {
	p := New("mock")

	err := p.Stream(
		context.Background(),
		provider.GenerateRequest{},
		func(provider.StreamChunk) error { return nil },
	)

	if !errors.Is(err, provider.ErrInvalidRequest) {
		t.Fatalf("error = %v, want ErrInvalidRequest", err)
	}
}

func TestStreamRespectsCancellation(t *testing.T) {
	p := New("mock")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	request := provider.GenerateRequest{
		Model: "mock-model",
		Messages: []provider.Message{
			{Role: "user", Content: "Hello"},
		},
	}

	err := p.Stream(ctx, request, func(provider.StreamChunk) error {
		t.Fatal("handler should not be called after cancellation")
		return nil
	})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
