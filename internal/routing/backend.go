// Package routing contains the backend pool and the routing policies.
// See docs/DESIGN.md, section 5.
package routing

import (
	"sync/atomic"
	"time"

	"github.com/nishamurthy-22/TokenGate/internal/config"
)

// Backend is one mock LLM server as seen by one gateway. The load counters
// only include requests from this gateway: gateways do not share load data.
type Backend struct {
	ID                string
	URL               string
	OpenRequests      atomic.Int64
	OutstandingTokens atomic.Int64
	healthy           atomic.Bool
	breaker           *CircuitBreaker
}

// Healthy reports whether the backend passes active health checks. The circuit
// breaker is a separate routing gate.
func (b *Backend) Healthy() bool { return b.healthy.Load() }

// SetHealthy marks the backend healthy or unhealthy.
func (b *Backend) SetHealthy(v bool) { b.healthy.Store(v) }

// ConfigureCircuitBreaker enables request-failure protection for this backend.
func (b *Backend) ConfigureCircuitBreaker(threshold int, openFor time.Duration) {
	b.breaker = NewCircuitBreaker(threshold, openFor)
}

// BreakerState returns the current breaker state. A backend without a breaker
// is always considered closed.
func (b *Backend) BreakerState() BreakerState {
	if b.breaker == nil {
		return BreakerClosed
	}
	return b.breaker.State()
}

// Acquire reserves permission to send one request to this backend.
func (b *Backend) Acquire() (*BreakerPermit, bool) {
	if b.breaker == nil {
		return &BreakerPermit{}, true
	}
	return b.breaker.Acquire()
}

func (b *Backend) available() bool {
	return b.breaker == nil || b.breaker.Available()
}

// Pool is the fixed set of backends a gateway can route to.
type Pool struct {
	backends []*Backend
}

// NewPool creates a pool. All backends start healthy.
func NewPool(cfgs []config.BackendConfig) *Pool {
	p := &Pool{}
	for _, c := range cfgs {
		b := &Backend{ID: c.ID, URL: c.URL}
		b.SetHealthy(true)
		p.backends = append(p.backends, b)
	}
	return p
}

// All returns every backend.
func (p *Pool) All() []*Backend {
	return p.backends
}

// ConfigureCircuitBreakers enables one independent breaker per backend.
func (p *Pool) ConfigureCircuitBreakers(threshold int, openFor time.Duration) {
	for _, b := range p.backends {
		b.ConfigureCircuitBreaker(threshold, openFor)
	}
}

// Healthy returns backends that pass active health checks, are allowed by the
// circuit breaker, and are not in exclude.
func (p *Pool) Healthy(exclude map[string]bool) []*Backend {
	out := make([]*Backend, 0, len(p.backends))
	for _, b := range p.backends {
		if b.Healthy() && b.available() && !exclude[b.ID] {
			out = append(out, b)
		}
	}
	return out
}
