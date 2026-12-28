package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	HTTPPort          string
	ReadHeaderTimeout time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
	InferenceTimeout  time.Duration
}

func Load() (Config, error) {
	port := getEnv("HTTP_PORT", "8080")

	idleTimeout, err := getDurationEnv(
		"IDLE_TIMEOUT_SECONDS", 60,
	)
	if err != nil {
		return Config{}, err
	}

	shutdownTimeout, err := getDurationEnv(
		"SHUTDOWN_TIMEOUT_SECONDS", 10,
	)
	if err != nil {
		return Config{}, err
	}

	inferenceTimeout, err := getDurationEnv(
		"INFERENCE_TIMEOUT_SECONDS", 90,
	)
	if err != nil {
		return Config{}, err
	}

	return Config{
		HTTPPort:          port,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       idleTimeout,
		ShutdownTimeout:   shutdownTimeout,
		InferenceTimeout:  inferenceTimeout,
	}, nil
}

func getEnv(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

func getDurationEnv(key string, fallback int) (time.Duration, error) {
	value := getEnv(key, strconv.Itoa(fallback))

	seconds, err := strconv.Atoi(value)
	if err != nil || seconds <= 0 {
		return 0, fmt.Errorf(
			"invalid %s: expected positive integer seconds",
			key,
		)
	}

	return time.Duration(seconds) * time.Second, nil
}
