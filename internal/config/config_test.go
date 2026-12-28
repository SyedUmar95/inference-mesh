package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("HTTP_PORT", "")
	t.Setenv("IDLE_TIMEOUT_SECONDS", "")
	t.Setenv("SHUTDOWN_TIMEOUT_SECONDS", "")
	t.Setenv("INFERENCE_TIMEOUT_SECONDS", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.HTTPPort != "8080" {
		t.Errorf("expected port 8080, got %s", cfg.HTTPPort)
	}

	if cfg.IdleTimeout != 60*time.Second {
		t.Errorf("expected idle timeout 60s, got %v", cfg.IdleTimeout)
	}

	if cfg.ShutdownTimeout != 10*time.Second {
		t.Errorf("expected shutdown timeout 10s, got %v", cfg.ShutdownTimeout)
	}
	if cfg.InferenceTimeout != 90*time.Second {
		t.Errorf(
			"expected inference timeout 90s, got %v",
			cfg.InferenceTimeout,
		)
	}
}

func TestLoadCustomTimeouts(t *testing.T) {
	t.Setenv("HTTP_PORT", "9090")
	t.Setenv("IDLE_TIMEOUT_SECONDS", "120")
	t.Setenv("SHUTDOWN_TIMEOUT_SECONDS", "30")
	t.Setenv("INFERENCE_TIMEOUT_SECONDS", "45")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.HTTPPort != "9090" {
		t.Errorf("expected port 9090, got %s", cfg.HTTPPort)
	}

	if cfg.IdleTimeout != 120*time.Second {
		t.Errorf("expected 120s, got %v", cfg.IdleTimeout)
	}

	if cfg.ShutdownTimeout != 30*time.Second {
		t.Errorf("expected 30s, got %v", cfg.ShutdownTimeout)
	}
	if cfg.InferenceTimeout != 45*time.Second {
		t.Errorf(
			"expected inference timeout 45s, got %v",
			cfg.InferenceTimeout,
		)
	}
}

func TestLoadRejectsInvalidTimeouts(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{"invalid idle timeout", "IDLE_TIMEOUT_SECONDS", "abc"},
		{"negative idle timeout", "IDLE_TIMEOUT_SECONDS", "-1"},
		{"zero shutdown timeout", "SHUTDOWN_TIMEOUT_SECONDS", "0"},
		{"invalid inference timeout", "INFERENCE_TIMEOUT_SECONDS", "abc"},
		{"negative inference timeout", "INFERENCE_TIMEOUT_SECONDS", "-1"},
		{"zero inference timeout", "INFERENCE_TIMEOUT_SECONDS", "0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("IDLE_TIMEOUT_SECONDS", "")
			t.Setenv("SHUTDOWN_TIMEOUT_SECONDS", "")
			t.Setenv(tt.key, tt.value)

			_, err := Load()
			if err == nil {
				t.Fatal("expected configuration error")
			}
		})
	}
}
