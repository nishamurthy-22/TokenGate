package gateway

import "testing"

func TestReplyEstimatorWarmup(t *testing.T) {
	e := newReplyEstimator(1.25)
	for i := 0; i < replyWarmup-1; i++ {
		e.observe("app", 10)
	}
	if got := e.replyTokens("app", 100); got != 100 {
		t.Fatalf("before warm-up should reserve max_tokens, got %d", got)
	}
	e.observe("app", 10)
	// average 10, margin 1.25 -> ceil(12.5) = 13
	if got := e.replyTokens("app", 100); got != 13 {
		t.Fatalf("after warm-up expected 13, got %d", got)
	}
}

func TestReplyEstimatorNeverAboveMaxTokens(t *testing.T) {
	e := newReplyEstimator(1.25)
	for i := 0; i < replyWarmup; i++ {
		e.observe("app", 80)
	}
	if got := e.replyTokens("app", 32); got != 32 {
		t.Fatalf("expected cap at max_tokens 32, got %d", got)
	}
}

func TestReplyEstimatorAppsAreSeparate(t *testing.T) {
	e := newReplyEstimator(1)
	for i := 0; i < replyWarmup; i++ {
		e.observe("short", 4)
		e.observe("long", 400)
	}
	if got := e.replyTokens("short", 512); got != 4 {
		t.Fatalf("short app: expected 4, got %d", got)
	}
	if got := e.replyTokens("long", 512); got != 400 {
		t.Fatalf("long app: expected 400, got %d", got)
	}
	if got := e.replyTokens("new", 512); got != 512 {
		t.Fatalf("unseen app should reserve max_tokens, got %d", got)
	}
}

func TestReplyEstimatorFollowsChanges(t *testing.T) {
	e := newReplyEstimator(1)
	for i := 0; i < replyWarmup; i++ {
		e.observe("app", 10)
	}
	for i := 0; i < 50; i++ {
		e.observe("app", 100)
	}
	// After 50 replies at weight 0.1 the average is within 1% of 100.
	if got := e.replyTokens("app", 512); got < 99 || got > 100 {
		t.Fatalf("average did not move to the new reply length, got %d", got)
	}
}

func TestReplyEstimatorIgnoresEmptyReplies(t *testing.T) {
	e := newReplyEstimator(1)
	for i := 0; i < replyWarmup; i++ {
		e.observe("app", 0)
	}
	if got := e.replyTokens("app", 64); got != 64 {
		t.Fatalf("empty replies should not count toward warm-up, got %d", got)
	}
}
