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
