package gateway

import (
	"math"
	"sync"
)

const (
	// replyWeight is how much one new reply moves an app's average once the
	// warm-up is over. Small enough that one long reply does not swing it.
	replyWeight = 0.1
	// replyWarmup is how many finished replies an app needs before its
	// average is used. Until then the gateway reserves the full max_tokens.
	replyWarmup = 20
)

// replyEstimator keeps a running average of reply length per app, used when
// RESERVE_MODE=average. Each gateway learns from the requests it served
// itself; the averages are not shared and start over when it restarts.
type replyEstimator struct {
	margin float64

	mu   sync.Mutex
	apps map[string]*replyStats
}

type replyStats struct {
	avg  float64
	seen int
}

func newReplyEstimator(margin float64) *replyEstimator {
	if margin < 1 {
		margin = 1
	}
	return &replyEstimator{margin: margin, apps: make(map[string]*replyStats)}
}

// replyTokens returns how many reply tokens to reserve for the app: margin x
// its average reply, but never more than maxTokens. During the warm-up it
// returns maxTokens.
func (e *replyEstimator) replyTokens(appID string, maxTokens int) int {
	e.mu.Lock()
	s := e.apps[appID]
	var avg float64
	var seen int
	if s != nil {
		avg, seen = s.avg, s.seen
	}
	e.mu.Unlock()

	if seen < replyWarmup {
		return maxTokens
	}
	n := int(math.Ceil(avg * e.margin))
	if n < 1 {
		n = 1
	}
	if n > maxTokens {
		n = maxTokens
	}
	return n
}

// observe records the length of a reply that finished normally.
func (e *replyEstimator) observe(appID string, completionTokens int) {
	if completionTokens <= 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.apps[appID]
	if s == nil {
		s = &replyStats{}
		e.apps[appID] = s
	}
	s.seen++
	// Plain mean while warming up, then a moving average so the estimate
	// follows changes in how an app is used.
	w := 1 / float64(s.seen)
	if w < replyWeight {
		w = replyWeight
	}
	s.avg += w * (float64(completionTokens) - s.avg)
}
