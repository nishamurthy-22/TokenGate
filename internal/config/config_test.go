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

func TestLoadGatewayReserveDefaults(t *testing.T) {
	t.Setenv("RESERVE_MODE", "")
	t.Setenv("RESERVE_MARGIN", "")
	cfg := LoadGateway()
	if cfg.ReserveMode != "max" || cfg.ReserveMargin != 1.25 {
		t.Fatalf("unexpected reserve defaults: mode=%q margin=%v", cfg.ReserveMode, cfg.ReserveMargin)
	}
}

func TestLoadGatewayReserveOverrides(t *testing.T) {
	t.Setenv("RESERVE_MODE", "average")
	t.Setenv("RESERVE_MARGIN", "1.5")
	cfg := LoadGateway()
	if cfg.ReserveMode != "average" || cfg.ReserveMargin != 1.5 {
		t.Fatalf("unexpected reserve overrides: mode=%q margin=%v", cfg.ReserveMode, cfg.ReserveMargin)
	}

	t.Setenv("RESERVE_MARGIN", "0.5")
	if got := LoadGateway().ReserveMargin; got != 1.25 {
		t.Fatalf("margin below 1 should fall back to 1.25, got %v", got)
	}
}
