package mock

import (
	"context"
	"fmt"

	"github.com/SyedUmar95/inference-mesh/internal/provider"
)

type Provider struct {
	name string
}

var (
	_ provider.Provider          = (*Provider)(nil)
	_ provider.StreamingProvider = (*Provider)(nil)
)

func New(name string) *Provider {
	return &Provider{name: name}
}

func (p *Provider) Name() string {
	return p.name
}

func (p *Provider) Generate(
	ctx context.Context,
	request provider.GenerateRequest,
) (provider.GenerateResponse, error) {
	if err := ctx.Err(); err != nil {
		return provider.GenerateResponse{}, err
	}

	if request.Model == "" || len(request.Messages) == 0 {
		return provider.GenerateResponse{}, provider.ErrInvalidRequest
	}

	lastMessage := request.Messages[len(request.Messages)-1]

	return provider.GenerateResponse{
		ID:           "mock-response-001",
		Model:        request.Model,
		Provider:     p.name,
		Content:      fmt.Sprintf("Mock response to: %s", lastMessage.Content),
		InputTokens:  10,
		OutputTokens: 8,
	}, nil
}

func (p *Provider) Stream(
	ctx context.Context,
	request provider.GenerateRequest,
	handler provider.StreamHandler,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if request.Model == "" || len(request.Messages) == 0 || handler == nil {
		return provider.ErrInvalidRequest
	}

	lastMessage := request.Messages[len(request.Messages)-1]
	content := []rune(fmt.Sprintf(
		"Mock response to: %s",
		lastMessage.Content,
	))

	const chunkSize = 8

	for start := 0; start < len(content); start += chunkSize {
		if err := ctx.Err(); err != nil {
			return err
		}

		end := start + chunkSize
		if end > len(content) {
			end = len(content)
		}

		chunk := provider.StreamChunk{
			Content: string(content[start:end]),
		}

		if err := handler(chunk); err != nil {
			return err
		}
	}

	return nil
}
