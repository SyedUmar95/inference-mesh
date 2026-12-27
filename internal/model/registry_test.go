package model

import (
	"errors"
	"testing"

	"github.com/SyedUmar95/inference-mesh/internal/provider/mock"
)

func newTestRegistry(t *testing.T) *Registry {
	t.Helper()

	registry := NewRegistry()

	if err := registry.RegisterProvider(mock.New("local-mock")); err != nil {
		t.Fatalf("RegisterProvider() error: %v", err)
	}

	return registry
}

func TestRegisterAndResolveModel(t *testing.T) {
	registry := newTestRegistry(t)

	definition := Definition{
		ID:              "fast-chat",
		ProviderName:    "local-mock",
		ProviderModelID: "mock-chat-v1",
		Capabilities:    []Capability{CapabilityChat},
		Enabled:         true,
	}

	if err := registry.RegisterModel(definition); err != nil {
		t.Fatalf("RegisterModel() error: %v", err)
	}

	resolved, p, err := registry.Resolve("fast-chat")
	if err != nil {
		t.Fatalf("Resolve() error: %v", err)
	}

	if resolved.ProviderModelID != "mock-chat-v1" {
		t.Errorf("unexpected provider model ID: %s", resolved.ProviderModelID)
	}

	if p.Name() != "local-mock" {
		t.Errorf("unexpected provider: %s", p.Name())
	}
}

func TestResolveUnknownModel(t *testing.T) {
	registry := newTestRegistry(t)

	_, _, err := registry.Resolve("unknown-model")

	if !errors.Is(err, ErrModelNotFound) {
		t.Fatalf("expected ErrModelNotFound, got %v", err)
	}
}

func TestRegisterDuplicateModel(t *testing.T) {
	registry := newTestRegistry(t)

	definition := Definition{
		ID:              "fast-chat",
		ProviderName:    "local-mock",
		ProviderModelID: "mock-chat-v1",
		Enabled:         true,
	}

	if err := registry.RegisterModel(definition); err != nil {
		t.Fatalf("first registration failed: %v", err)
	}

	err := registry.RegisterModel(definition)

	if !errors.Is(err, ErrDuplicateModel) {
		t.Fatalf("expected ErrDuplicateModel, got %v", err)
	}
}

func TestResolveDisabledModel(t *testing.T) {
	registry := newTestRegistry(t)

	definition := Definition{
		ID:              "disabled-chat",
		ProviderName:    "local-mock",
		ProviderModelID: "mock-chat-v1",
		Enabled:         false,
	}

	if err := registry.RegisterModel(definition); err != nil {
		t.Fatalf("RegisterModel() error: %v", err)
	}

	_, _, err := registry.Resolve("disabled-chat")

	if !errors.Is(err, ErrModelDisabled) {
		t.Fatalf("expected ErrModelDisabled, got %v", err)
	}
}

func TestRegisterModelWithUnknownProvider(t *testing.T) {
	registry := NewRegistry()

	err := registry.RegisterModel(Definition{
		ID:              "fast-chat",
		ProviderName:    "missing-provider",
		ProviderModelID: "model-v1",
		Enabled:         true,
	})

	if !errors.Is(err, ErrProviderNotFound) {
		t.Fatalf("expected ErrProviderNotFound, got %v", err)
	}
}
