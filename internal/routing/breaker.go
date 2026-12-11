package routing

import (
	"sync"
	"time"
)

// BreakerState is the state of one backend's circuit breaker.
type BreakerState int

const (
	BreakerClosed BreakerState = iota
	BreakerHalfOpen
	BreakerOpen
)

// BreakerOutcome describes whether an admitted request proved the backend
// healthy, proved it unhealthy, or provided no useful signal (for example,
// because the client disconnected).
type BreakerOutcome int

const (
	BreakerNeutral BreakerOutcome = iota
	BreakerSuccess
	BreakerFailure
)

// CircuitBreaker protects one backend. State is local to a gateway because
// each gateway has its own view of backend request failures.
type CircuitBreaker struct {
	mu sync.Mutex

	threshold int
	openFor   time.Duration
	now       func() time.Time

	state        BreakerState
	failures     int
	openedAt     time.Time
	trialRunning bool
	generation   uint64
}

// BreakerPermit represents one request admitted by a circuit breaker. The
// generation prevents late completions from an older state from changing the
// current state.
type BreakerPermit struct {
	breaker    *CircuitBreaker
	generation uint64
	trial      bool
	once       sync.Once
}

// NewCircuitBreaker returns a closed circuit breaker.
func NewCircuitBreaker(threshold int, openFor time.Duration) *CircuitBreaker {
	if threshold < 1 {
		threshold = 1
	}
	if openFor <= 0 {
		openFor = time.Second
	}
	return &CircuitBreaker{
		threshold: threshold,
		openFor:   openFor,
		now:       time.Now,
		state:     BreakerClosed,
	}
}

// State returns the current state. Merely observing the breaker after its
// cooldown has elapsed moves it from open to half-open.
func (b *CircuitBreaker) State() BreakerState {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.advanceLocked()
	return b.state
}

// Available reports whether the breaker could admit a request. Call Acquire
// after a backend is selected; Available does not reserve the half-open trial.
func (b *CircuitBreaker) Available() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.advanceLocked()
	return b.state == BreakerClosed || (b.state == BreakerHalfOpen && !b.trialRunning)
}

// Acquire admits a request and reserves the sole half-open trial when needed.
func (b *CircuitBreaker) Acquire() (*BreakerPermit, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.advanceLocked()
	switch b.state {
	case BreakerClosed:
		return &BreakerPermit{breaker: b, generation: b.generation}, true
	case BreakerHalfOpen:
		if b.trialRunning {
			return nil, false
		}
		b.trialRunning = true
		return &BreakerPermit{breaker: b, generation: b.generation, trial: true}, true
	default:
		return nil, false
	}
}

// Complete records the result once. A neutral half-open result releases the
// trial slot without closing or reopening the breaker.
func (p *BreakerPermit) Complete(outcome BreakerOutcome) {
	if p == nil || p.breaker == nil {
		return
	}
	p.once.Do(func() { p.breaker.complete(p, outcome) })
}

func (b *CircuitBreaker) complete(p *BreakerPermit, outcome BreakerOutcome) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if p.generation != b.generation {
		return
	}

	if p.trial {
		if b.state != BreakerHalfOpen || !b.trialRunning {
			return
		}
		b.trialRunning = false
		switch outcome {
		case BreakerSuccess:
			b.closeLocked()
		case BreakerFailure:
			b.openLocked()
		}
		return
	}

	if b.state != BreakerClosed {
		return
	}
	switch outcome {
	case BreakerSuccess:
		b.failures = 0
	case BreakerFailure:
		b.failures++
		if b.failures >= b.threshold {
			b.openLocked()
		}
	}
}

func (b *CircuitBreaker) advanceLocked() {
	if b.state == BreakerOpen && b.now().Sub(b.openedAt) >= b.openFor {
		b.state = BreakerHalfOpen
		b.trialRunning = false
		b.generation++
	}
}

func (b *CircuitBreaker) openLocked() {
	b.state = BreakerOpen
	b.failures = 0
	b.openedAt = b.now()
	b.trialRunning = false
	b.generation++
}

func (b *CircuitBreaker) closeLocked() {
	b.state = BreakerClosed
	b.failures = 0
	b.trialRunning = false
	b.generation++
}
