package routing

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testBreaker(threshold int) (*CircuitBreaker, *time.Time) {
	now := time.Unix(1000, 0)
	b := NewCircuitBreaker(threshold, 10*time.Second)
	b.now = func() time.Time { return now }
	return b, &now
}

func acquire(t *testing.T, b *CircuitBreaker) *BreakerPermit {
	t.Helper()
	p, ok := b.Acquire()
	if !ok {
		t.Fatal("breaker unexpectedly rejected request")
	}
	return p
}

func TestCircuitBreakerOpensAfterConsecutiveFailures(t *testing.T) {
	b, _ := testBreaker(2)
	acquire(t, b).Complete(BreakerFailure)
	if got := b.State(); got != BreakerClosed {
		t.Fatalf("after one failure state=%d, want closed", got)
	}
	acquire(t, b).Complete(BreakerFailure)
	if got := b.State(); got != BreakerOpen {
		t.Fatalf("after threshold state=%d, want open", got)
	}
	if _, ok := b.Acquire(); ok {
		t.Fatal("open breaker admitted a request")
	}
}

func TestCircuitBreakerSuccessResetsFailureStreak(t *testing.T) {
	b, _ := testBreaker(2)
	acquire(t, b).Complete(BreakerFailure)
	acquire(t, b).Complete(BreakerSuccess)
	acquire(t, b).Complete(BreakerFailure)
	if got := b.State(); got != BreakerClosed {
		t.Fatalf("state=%d, want closed after reset streak", got)
	}
}

func TestCircuitBreakerHalfOpenTrialClosesOrReopens(t *testing.T) {
	b, now := testBreaker(1)
	acquire(t, b).Complete(BreakerFailure)
	*now = now.Add(10 * time.Second)
	if got := b.State(); got != BreakerHalfOpen {
		t.Fatalf("state=%d, want half-open", got)
	}

	trial := acquire(t, b)
	if _, ok := b.Acquire(); ok {
		t.Fatal("half-open breaker admitted a second trial")
	}
	trial.Complete(BreakerFailure)
	if got := b.State(); got != BreakerOpen {
		t.Fatalf("failed trial state=%d, want open", got)
	}

	*now = now.Add(10 * time.Second)
	acquire(t, b).Complete(BreakerSuccess)
	if got := b.State(); got != BreakerClosed {
		t.Fatalf("successful trial state=%d, want closed", got)
	}
}

func TestCircuitBreakerNeutralTrialCanBeRetried(t *testing.T) {
	b, now := testBreaker(1)
	acquire(t, b).Complete(BreakerFailure)
	*now = now.Add(10 * time.Second)
	acquire(t, b).Complete(BreakerNeutral)
	if got := b.State(); got != BreakerHalfOpen {
		t.Fatalf("neutral trial state=%d, want half-open", got)
	}
	if _, ok := b.Acquire(); !ok {
		t.Fatal("neutral trial did not release the half-open slot")
	}
}

func TestCircuitBreakerOnlyAllowsOneConcurrentHalfOpenTrial(t *testing.T) {
	b, now := testBreaker(1)
	acquire(t, b).Complete(BreakerFailure)
	*now = now.Add(10 * time.Second)

	var admitted atomic.Int64
	var permitsMu sync.Mutex
	var permits []*BreakerPermit
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if permit, ok := b.Acquire(); ok {
				admitted.Add(1)
				permitsMu.Lock()
				permits = append(permits, permit)
				permitsMu.Unlock()
			}
		}()
	}
	wg.Wait()
	if got := admitted.Load(); got != 1 {
		t.Fatalf("admitted %d half-open trials, want 1", got)
	}
	permits[0].Complete(BreakerSuccess)
}

func TestCircuitBreakerIgnoresStaleCompletion(t *testing.T) {
	b, now := testBreaker(1)
	stale := acquire(t, b)
	acquire(t, b).Complete(BreakerFailure)
	*now = now.Add(10 * time.Second)
	trial := acquire(t, b)
	stale.Complete(BreakerSuccess)
	if got := b.State(); got != BreakerHalfOpen {
		t.Fatalf("stale completion changed state to %d", got)
	}
	trial.Complete(BreakerSuccess)
}
