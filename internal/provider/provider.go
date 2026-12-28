package provider

import "context"

// Provider defines the contract that every inference backend must implement.
type Provider interface {
	Name() string

	Generate(
		ctx context.Context,
		request GenerateRequest,
	) (GenerateResponse, error)
}

// StreamChunk represents one incremental piece of generated content.
type StreamChunk struct {
	Content string
}

// StreamHandler receives each incremental content chunk.
type StreamHandler func(StreamChunk) error

// StreamingProvider is an optional capability for providers that support streaming.
type StreamingProvider interface {
	Stream(
		ctx context.Context,
		request GenerateRequest,
		handler StreamHandler,
	) error
}
