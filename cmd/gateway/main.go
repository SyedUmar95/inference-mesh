package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/SyedUmar95/inference-mesh/internal/config"
	"github.com/SyedUmar95/inference-mesh/internal/httpapi"
	"github.com/SyedUmar95/inference-mesh/internal/metrics"
	"github.com/SyedUmar95/inference-mesh/internal/model"
	"github.com/SyedUmar95/inference-mesh/internal/provider/kodekloud"
	"github.com/SyedUmar95/inference-mesh/internal/router"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		logger.Error("configuration error", "error", err)
		os.Exit(1)
	}

	apiKey := os.Getenv("KODEKLOUD_API_KEY")
	if apiKey == "" {
		logger.Error("configuration error", "error", "KODEKLOUD_API_KEY is required")
		os.Exit(1)
	}

	registry := model.NewRegistry()

	kodekloudClient := kodekloud.New(apiKey)

	if err := registry.RegisterProvider(kodekloudClient); err != nil {
		logger.Error("provider registration failed", "error", err)
		os.Exit(1)
	}

	if err := registry.RegisterModel(model.Definition{
		ID:              "kodekloud-gpt",
		ProviderName:    "kodekloud",
		ProviderModelID: "gpt-5.4",
		Capabilities: []model.Capability{
			model.CapabilityChat,
		},
		Enabled: true,
	}); err != nil {
		logger.Error("model registration failed", "error", err)
		os.Exit(1)
	}

	gatewayMetrics := metrics.New()

	inferenceRouter := router.New(registry)

	server := &http.Server{
		Addr: ":" + cfg.HTTPPort,
		Handler: httpapi.NewServer(
			logger,
			inferenceRouter,
			cfg.InferenceTimeout,
			gatewayMetrics,
		),
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	go func() {
		logger.Info("starting inference gateway", "port", cfg.HTTPPort)

		if err := server.ListenAndServe(); err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "error", err)
			stop()
		}
	}()

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(
		context.Background(),
		cfg.ShutdownTimeout,
	)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
}
