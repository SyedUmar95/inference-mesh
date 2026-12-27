package model

import (
	"errors"
	"fmt"
	"sync"

	"github.com/SyedUmar95/inference-mesh/internal/provider"
)

var (
	ErrModelNotFound    = errors.New("model not found")
	ErrModelDisabled    = errors.New("model disabled")
	ErrProviderNotFound = errors.New("provider not found")
	ErrDuplicateModel   = errors.New("duplicate model")
)

type Registry struct {
	mu        sync.RWMutex
	models    map[string]Definition
	providers map[string]provider.Provider
}

func NewRegistry() *Registry {
	return &Registry{
		models:    make(map[string]Definition),
		providers: make(map[string]provider.Provider),
	}
}

func (r *Registry) RegisterProvider(p provider.Provider) error {
	if p == nil || p.Name() == "" {
		return fmt.Errorf("provider and provider name are required")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.providers[p.Name()]; exists {
		return fmt.Errorf("provider %q already registered", p.Name())
	}

	r.providers[p.Name()] = p
	return nil
}

func (r *Registry) RegisterModel(definition Definition) error {
	if definition.ID == "" ||
		definition.ProviderName == "" ||
		definition.ProviderModelID == "" {
		return fmt.Errorf("model ID, provider name and provider model ID are required")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.models[definition.ID]; exists {
		return fmt.Errorf("%w: %s", ErrDuplicateModel, definition.ID)
	}

	if _, exists := r.providers[definition.ProviderName]; !exists {
		return fmt.Errorf("%w: %s", ErrProviderNotFound, definition.ProviderName)
	}

	r.models[definition.ID] = definition
	return nil
}

func (r *Registry) Resolve(
	modelID string,
) (Definition, provider.Provider, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	definition, exists := r.models[modelID]
	if !exists {
		return Definition{}, nil, fmt.Errorf("%w: %s", ErrModelNotFound, modelID)
	}

	if !definition.Enabled {
		return Definition{}, nil, fmt.Errorf("%w: %s", ErrModelDisabled, modelID)
	}

	p, exists := r.providers[definition.ProviderName]
	if !exists {
		return Definition{}, nil, fmt.Errorf(
			"%w: %s",
			ErrProviderNotFound,
			definition.ProviderName,
		)
	}

	return definition, p, nil
}
