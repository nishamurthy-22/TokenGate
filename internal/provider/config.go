// Package provider adapts OpenAI-compatible model servers to TokenGate's
// internal backend protocol.
package provider

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// Config controls the OpenAI-compatible upstream provider.
type Config struct {
	ID             string
	Port           string
	BaseURL        string
	Model          string
	APIKey         string
	RequestTimeout time.Duration
}

// ConfigFromEnv loads provider settings. Ollama is the zero-configuration
// default; PROVIDER_API_KEY or OPENAI_API_KEY enables authenticated providers.
func ConfigFromEnv() Config {
	apiKey := os.Getenv("PROVIDER_API_KEY")
	if apiKey == "" {
		apiKey = os.Getenv("OPENAI_API_KEY")
	}
	timeout := 10 * time.Minute
	if raw := os.Getenv("PROVIDER_TIMEOUT"); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil {
			timeout = parsed
		}
	}
	return Config{
		ID:             env("PROVIDER_ID", "ollama"),
		Port:           env("PORT", "9000"),
		BaseURL:        strings.TrimRight(env("PROVIDER_BASE_URL", "http://host.docker.internal:11434/v1"), "/"),
		Model:          env("PROVIDER_MODEL", "llama3.2:3b"),
		APIKey:         apiKey,
		RequestTimeout: timeout,
	}
}

// Validate checks required provider settings.
func (c Config) Validate() error {
	if c.ID == "" || c.Port == "" || c.BaseURL == "" || c.Model == "" {
		return fmt.Errorf("provider id, port, base URL, and model are required")
	}
	if c.RequestTimeout <= 0 {
		return fmt.Errorf("provider timeout must be positive")
	}
	return nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
