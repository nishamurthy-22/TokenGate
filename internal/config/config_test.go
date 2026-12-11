package config

import (
	"testing"
	"time"
)

func TestLoadGatewayCircuitBreakerDefaults(t *testing.T) {
	t.Setenv("CIRCUIT_BREAKER", "")
	t.Setenv("BREAKER_FAILURE_THRESHOLD", "")
	t.Setenv("BREAKER_OPEN_MS", "")
	cfg := LoadGateway()
	if !cfg.CircuitBreaker || cfg.BreakerFailureThreshold != 5 || cfg.BreakerOpenTimeout != 10*time.Second {
		t.Fatalf("unexpected breaker defaults: %+v", cfg)
	}
}

func TestLoadGatewayCircuitBreakerOverrides(t *testing.T) {
	t.Setenv("CIRCUIT_BREAKER", "false")
	t.Setenv("BREAKER_FAILURE_THRESHOLD", "3")
	t.Setenv("BREAKER_OPEN_MS", "250")
	cfg := LoadGateway()
	if cfg.CircuitBreaker || cfg.BreakerFailureThreshold != 3 || cfg.BreakerOpenTimeout != 250*time.Millisecond {
		t.Fatalf("unexpected breaker overrides: %+v", cfg)
	}
}

func TestLoadGatewayRejectsInvalidBreakerDurations(t *testing.T) {
	t.Setenv("BREAKER_FAILURE_THRESHOLD", "0")
	t.Setenv("BREAKER_OPEN_MS", "-1")
	cfg := LoadGateway()
	if cfg.BreakerFailureThreshold != 5 || cfg.BreakerOpenTimeout != 10*time.Second {
		t.Fatalf("invalid values did not fall back to defaults: %+v", cfg)
	}
}
