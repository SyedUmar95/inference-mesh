package router

import (
	"context"
	"fmt"

	"github.com/SyedUmar95/inference-mesh/internal/model"
	"github.com/SyedUmar95/inference-mesh/internal/provider"
)

type Router struct {
	registry *model.Registry
}

func New(registry *model.Registry) *Router {
	return &Router{
		registry: registry,
	}
}

func (r *Router) Generate(
	ctx context.Context,
	request provider.GenerateRequest,
) (provider.GenerateResponse, error) {
	if request.Model == "" {
		return provider.GenerateResponse{}, provider.ErrInvalidRequest
	}

	definition, selectedProvider, err := r.registry.Resolve(request.Model)
	if err != nil {
		return provider.GenerateResponse{}, fmt.Errorf(
			"resolve model %q: %w",
			request.Model,
			err,
		)
	}

	// Replace the logical model ID with the provider-specific model ID.
	providerRequest := request
	providerRequest.Model = definition.ProviderModelID

	response, err := selectedProvider.Generate(ctx, providerRequest)
	if err != nil {
		return provider.GenerateResponse{}, fmt.Errorf(
			"provider %q generation failed: %w",
			selectedProvider.Name(),
			err,
		)
	}

	// Return the logical model ID to the client.
	response.Model = definition.ID
	response.Provider = selectedProvider.Name()

	return response, nil
}

func (r *Router) Stream(
	ctx context.Context,
	request provider.GenerateRequest,
	handler provider.StreamHandler,
) error {
	if request.Model == "" || len(request.Messages) == 0 || handler == nil {
		return provider.ErrInvalidRequest
	}

	definition, selectedProvider, err := r.registry.Resolve(request.Model)
	if err != nil {
		return fmt.Errorf(
			"resolve model %q: %w",
			request.Model,
			err,
		)
	}

	streamingProvider, ok := selectedProvider.(provider.StreamingProvider)
	if !ok {
		return fmt.Errorf(
			"provider %q does not support streaming: %w",
			selectedProvider.Name(),
			provider.ErrUnsupported,
		)
	}

	providerRequest := request
	providerRequest.Model = definition.ProviderModelID

	if err := streamingProvider.Stream(ctx, providerRequest, handler); err != nil {
		return fmt.Errorf(
			"provider %q streaming failed: %w",
			selectedProvider.Name(),
			err,
		)
	}

	return nil
}
