package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nishamurthy-22/TokenGate/internal/api"
	"github.com/nishamurthy-22/TokenGate/internal/config"
	"github.com/nishamurthy-22/TokenGate/internal/mock"
	"github.com/nishamurthy-22/TokenGate/internal/ratelimit"
	"github.com/nishamurthy-22/TokenGate/internal/routing"
)

const body5 = `{"messages":[{"role":"user","content":"hi"}],"max_tokens":5}`

var bigQuota = map[string]config.Quota{"app": {Capacity: 100000}}

func startMock(t *testing.T, id string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(mock.NewServer(mock.Config{
		ID: id, TokensPerSec: 10000, OutputMinFrac: 1, OutputMaxFrac: 1,
		Seed: 1, MaxConcurrency: 8, MaxQueue: 16,
	}).Handler())
	t.Cleanup(srv.Close)
	return srv
}

func breakMock(t *testing.T, srv *httptest.Server) {
	t.Helper()
	resp, err := http.Post(srv.URL+"/admin/fail?mode=error", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

func startGateway(t *testing.T, backends []*httptest.Server, lim ratelimit.Limiter,
	quotas map[string]config.Quota, change func(*config.Gateway)) *httptest.Server {
	t.Helper()
	var cfgs []config.BackendConfig
	for i, b := range backends {
		cfgs = append(cfgs, config.BackendConfig{ID: fmt.Sprintf("b%d", i), URL: b.URL})
	}
	cfg := config.Gateway{ID: "gw-test", FailMode: "fail_closed", GatewayCount: 1, MaxRetries: 1}
	if change != nil {
		change(&cfg)
	}
	policy, err := routing.NewPolicy("round_robin")
	if err != nil {
		t.Fatal(err)
	}
	g, err := New(cfg, quotas, routing.NewPool(cfgs), policy, lim)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(g.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func chat(t *testing.T, url, app, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url+"/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if app != "" {
		req.Header.Set(api.HeaderAppID, app)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// readStream returns the number of token events and the final event.
func readStream(t *testing.T, resp *http.Response) (int, api.StreamEvent) {
	t.Helper()
	defer resp.Body.Close()
	r := api.NewEventReader(resp.Body)
	tokens := 0
	for {
		data, err := r.Next()
		if err != nil {
			t.Fatalf("stream ended without final event after %d tokens: %v", tokens, err)
		}
		var ev api.StreamEvent
		if err := json.Unmarshal(data, &ev); err != nil {
			t.Fatal(err)
		}
		if ev.Done {
			return tokens, ev
		}
		tokens++
	}
}

func errorCode(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	var body api.ErrorBody
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body.Error
}

func TestStreamsThroughGateway(t *testing.T) {
	gw := startGateway(t, []*httptest.Server{startMock(t, "m")}, ratelimit.Noop{}, bigQuota, nil)
	resp := chat(t, gw.URL, "app", body5)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if got := resp.Header.Get(api.HeaderBackendID); got != "b0" {
		t.Errorf("backend header %q", got)
	}
	tokens, final := readStream(t, resp)
	if tokens != 5 || final.Usage == nil || final.Usage.CompletionTokens != 5 || final.Error != "" {
		t.Fatalf("got %d tokens, final %+v", tokens, final)
	}
}

func TestNonStreamThroughGateway(t *testing.T) {
	gw := startGateway(t, []*httptest.Server{startMock(t, "m")}, ratelimit.Noop{}, bigQuota, nil)
	resp := chat(t, gw.URL, "app", `{"messages":[{"role":"user","content":"hi"}],"max_tokens":3,"stream":false}`)
	defer resp.Body.Close()
	var out api.ChatResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Content != "tok0 tok1 tok2" || out.Usage.CompletionTokens != 3 {
		t.Fatalf("unexpected response %+v", out)
	}
}

func TestUnknownApp(t *testing.T) {
	gw := startGateway(t, []*httptest.Server{startMock(t, "m")}, ratelimit.Noop{}, bigQuota, nil)
	resp := chat(t, gw.URL, "", body5)
	if resp.StatusCode != http.StatusUnauthorized || errorCode(t, resp) != api.ErrUnknownApp {
		t.Fatalf("expected 401 unknown_app, got %d", resp.StatusCode)
	}
}

func TestOverBudget(t *testing.T) {
	quotas := map[string]config.Quota{"app": {Capacity: 100}}
	gw := startGateway(t, []*httptest.Server{startMock(t, "m")}, ratelimit.NewLocal(quotas, 1), quotas, nil)
	body := `{"messages":[{"role":"user","content":"hi"}],"max_tokens":90}`

	first := chat(t, gw.URL, "app", body) // costs 91 of 100
	if first.StatusCode != http.StatusOK {
		t.Fatalf("first request: status %d", first.StatusCode)
	}
	readStream(t, first)

	second := chat(t, gw.URL, "app", body)
	if second.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second request: expected 429, got %d", second.StatusCode)
	}
	if second.Header.Get("Retry-After") == "" {
		t.Error("missing Retry-After header")
	}
	if code := errorCode(t, second); code != api.ErrOverBudget {
		t.Fatalf("expected over_budget, got %s", code)
	}
}

func TestExceedsCapacity(t *testing.T) {
	quotas := map[string]config.Quota{"app": {Capacity: 100}}
	gw := startGateway(t, []*httptest.Server{startMock(t, "m")}, ratelimit.NewLocal(quotas, 1), quotas, nil)
	resp := chat(t, gw.URL, "app", `{"messages":[{"role":"user","content":"hi"}],"max_tokens":200}`)
	if resp.StatusCode != http.StatusTooManyRequests || errorCode(t, resp) != api.ErrExceedsCapacity {
		t.Fatalf("expected 429 exceeds_capacity, got %d", resp.StatusCode)
	}
}

func TestRetriesOnFailedBackend(t *testing.T) {
	bad, good := startMock(t, "bad"), startMock(t, "good")
	breakMock(t, bad)
	gw := startGateway(t, []*httptest.Server{bad, good}, ratelimit.Noop{}, bigQuota, nil)
	for i := 0; i < 4; i++ {
		resp := chat(t, gw.URL, "app", body5)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("request %d: status %d", i, resp.StatusCode)
		}
		if got := resp.Header.Get(api.HeaderBackendID); got != "b1" {
			t.Fatalf("request %d served by %s, want b1", i, got)
		}
		readStream(t, resp)
	}
}

func TestNoRetryGivesBackendError(t *testing.T) {
	bad, good := startMock(t, "bad"), startMock(t, "good")
	breakMock(t, bad)
	gw := startGateway(t, []*httptest.Server{bad, good}, ratelimit.Noop{}, bigQuota,
		func(c *config.Gateway) { c.MaxRetries = 0 })

	first := chat(t, gw.URL, "app", body5) // round robin starts with b0 (broken)
	if first.StatusCode != http.StatusBadGateway || errorCode(t, first) != api.ErrBackendError {
		t.Fatalf("expected 502 backend_error, got %d", first.StatusCode)
	}
	second := chat(t, gw.URL, "app", body5)
	if second.StatusCode != http.StatusOK {
		t.Fatalf("second request: status %d", second.StatusCode)
	}
	readStream(t, second)
}

func TestCircuitBreakerStopsRoutingToFailingBackend(t *testing.T) {
	bad, good := startMock(t, "bad"), startMock(t, "good")
	breakMock(t, bad)
	gw := startGateway(t, []*httptest.Server{bad, good}, ratelimit.Noop{}, bigQuota,
		func(c *config.Gateway) {
			c.MaxRetries = 0
			c.CircuitBreaker = true
			c.BreakerFailureThreshold = 2
			c.BreakerOpenTimeout = time.Hour
		})

	for i := 0; i < 4; i++ {
		resp := chat(t, gw.URL, "app", body5)
		if i%2 == 0 {
			if resp.StatusCode != http.StatusBadGateway || errorCode(t, resp) != api.ErrBackendError {
				t.Fatalf("request %d: expected failed backend, got %d", i, resp.StatusCode)
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("request %d: expected healthy backend, got %d", i, resp.StatusCode)
		}
		readStream(t, resp)
	}

	// The two failures open b0's breaker. Round robin would otherwise choose
	// b0 here, so a successful b1 response proves that b0 was removed.
	resp := chat(t, gw.URL, "app", body5)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("after breaker opened: status %d", resp.StatusCode)
	}
	if got := resp.Header.Get(api.HeaderBackendID); got != "b1" {
		t.Fatalf("after breaker opened: backend=%s, want b1", got)
	}
	readStream(t, resp)
}

func TestOpenCircuitReturnsNoBackend(t *testing.T) {
	bad := startMock(t, "bad")
	breakMock(t, bad)
	gw := startGateway(t, []*httptest.Server{bad}, ratelimit.Noop{}, bigQuota,
		func(c *config.Gateway) {
			c.MaxRetries = 0
			c.CircuitBreaker = true
			c.BreakerFailureThreshold = 1
			c.BreakerOpenTimeout = time.Hour
		})

	first := chat(t, gw.URL, "app", body5)
	if first.StatusCode != http.StatusBadGateway || errorCode(t, first) != api.ErrBackendError {
		t.Fatalf("first request: expected 502 backend_error, got %d", first.StatusCode)
	}
	second := chat(t, gw.URL, "app", body5)
	if second.StatusCode != http.StatusServiceUnavailable || errorCode(t, second) != api.ErrNoBackend {
		t.Fatalf("open circuit: expected 503 no_backend, got %d", second.StatusCode)
	}
}

type downLimiter struct{}

func (downLimiter) Reserve(context.Context, string, string, int) (bool, error) {
	return false, errors.New("redis down")
}

func (downLimiter) Settle(context.Context, string, string, int, int) error {
	return errors.New("redis down")
}

func TestFailModes(t *testing.T) {
	backend := startMock(t, "m")

	closed := startGateway(t, []*httptest.Server{backend}, downLimiter{}, bigQuota, nil)
	resp := chat(t, closed.URL, "app", body5)
	if resp.StatusCode != http.StatusServiceUnavailable || errorCode(t, resp) != api.ErrLimiterUnavailable {
		t.Fatalf("fail_closed: expected 503 limiter_unavailable, got %d", resp.StatusCode)
	}

	for _, mode := range []string{"fail_open", "fail_local"} {
		mode := mode
		gw := startGateway(t, []*httptest.Server{backend}, downLimiter{}, bigQuota,
			func(c *config.Gateway) { c.FailMode = mode })
		resp := chat(t, gw.URL, "app", body5)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", mode, resp.StatusCode)
		}
		readStream(t, resp)
	}
}

func TestOutstandingTokensCountRemainingWork(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }

	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api.SetSSEHeaders(w.Header())
		w.WriteHeader(http.StatusOK)
		for i := 0; i < 3; i++ {
			_ = api.WriteEvent(w, api.TokenEvent{Token: "t", Index: i})
		}
		<-release
		_ = api.WriteEvent(w, api.FinalEvent{Done: true, Usage: api.Usage{PromptTokens: 1, CompletionTokens: 3}})
	}))
	t.Cleanup(backend.Close)

	pool := routing.NewPool([]config.BackendConfig{{ID: "b0", URL: backend.URL}})
	policy, err := routing.NewPolicy("least_tokens")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Gateway{ID: "gw-test", FailMode: "fail_closed", GatewayCount: 1}
	g, err := New(cfg, bigQuota, pool, policy, ratelimit.Noop{})
	if err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(g.Handler())
	t.Cleanup(gw.Close)
	// Registered last so it runs first: a failed test never leaves the backend blocked.
	t.Cleanup(unblock)

	// "hi" is estimated as 1 prompt token, so the reservation is 1 + 10 = 11.
	resp := chat(t, gw.URL, "app", `{"messages":[{"role":"user","content":"hi"}],"max_tokens":10}`)
	defer resp.Body.Close()
	reader := api.NewEventReader(resp.Body)
	for i := 0; i < 3; i++ {
		if _, err := reader.Next(); err != nil {
			t.Fatalf("token %d: %v", i, err)
		}
	}

	b := pool.All()[0]
	if got := b.OutstandingTokens.Load(); got != 8 {
		t.Fatalf("outstanding tokens after 3 streamed tokens = %d, want 8", got)
	}

	unblock()
	if _, err := reader.Next(); err != nil {
		t.Fatalf("final event: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for b.OutstandingTokens.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := b.OutstandingTokens.Load(); got != 0 {
		t.Fatalf("outstanding tokens after the request = %d, want 0", got)
	}
}

// recordingLimiter admits everything and remembers what was reserved and
// settled, in order.
type recordingLimiter struct {
	mu       sync.Mutex
	reserved []int
	settled  [][2]int // reserved, used
}

func (l *recordingLimiter) Reserve(_ context.Context, _, _ string, cost int) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reserved = append(l.reserved, cost)
	return true, nil
}

func (l *recordingLimiter) Settle(_ context.Context, _, _ string, reserved, used int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.settled = append(l.settled, [2]int{reserved, used})
	return nil
}

// waitSettled waits until n requests have been settled (the gateway settles
// just after the client has read the final event) and returns the last one.
func (l *recordingLimiter) waitSettled(t *testing.T, n int) (reserved int, settled [2]int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		l.mu.Lock()
		done := len(l.settled) >= n
		if done {
			reserved, settled = l.reserved[len(l.reserved)-1], l.settled[len(l.settled)-1]
		}
		l.mu.Unlock()
		if done {
			return reserved, settled
		}
		if time.Now().After(deadline) {
			t.Fatalf("request %d was never settled", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestAverageReserveMode(t *testing.T) {
	// Every reply is a quarter of max_tokens: max_tokens 40 gives 10 tokens.
	backend := httptest.NewServer(mock.NewServer(mock.Config{
		ID: "m", TokensPerSec: 10000, OutputMinFrac: 0.25, OutputMaxFrac: 0.25,
		Seed: 1, MaxConcurrency: 8, MaxQueue: 16,
	}).Handler())
	t.Cleanup(backend.Close)

	lim := &recordingLimiter{}
	gw := startGateway(t, []*httptest.Server{backend}, lim, bigQuota, func(c *config.Gateway) {
		c.ReserveMode = "average"
		c.ReserveMargin = 1.25
	})
	sent := 0
	send := func(maxTokens int) (reserved int, settled [2]int) {
		t.Helper()
		body := fmt.Sprintf(`{"messages":[{"role":"user","content":"hi"}],"max_tokens":%d}`, maxTokens)
		resp := chat(t, gw.URL, "app", body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		readStream(t, resp)
		sent++
		return lim.waitSettled(t, sent)
	}

	// Warm-up: the full worst case is reserved ("hi" is 1 prompt token).
	for i := 0; i < replyWarmup; i++ {
		if reserved, settled := send(40); reserved != 41 || settled != [2]int{41, 11} {
			t.Fatalf("warm-up request %d: reserved %d, settled %v", i, reserved, settled)
		}
	}

	// Afterwards only 1 + ceil(10 x 1.25) = 14 is held, and 3 is refunded.
	if reserved, settled := send(40); reserved != 14 || settled != [2]int{14, 11} {
		t.Fatalf("after warm-up: reserved %d, settled %v", reserved, settled)
	}

	// A reply much longer than usual still reserves 14; settle is told the
	// real usage (1 + 100) so the extra is charged as overshoot.
	if reserved, settled := send(400); reserved != 14 || settled != [2]int{14, 101} {
		t.Fatalf("long reply: reserved %d, settled %v", reserved, settled)
	}
}

func TestAverageModeStillRefusesOverCapacity(t *testing.T) {
	quotas := map[string]config.Quota{"app": {Capacity: 100}}
	gw := startGateway(t, []*httptest.Server{startMock(t, "m")}, ratelimit.NewLocal(quotas, 1), quotas,
		func(c *config.Gateway) { c.ReserveMode = "average" })
	resp := chat(t, gw.URL, "app", `{"messages":[{"role":"user","content":"hi"}],"max_tokens":200}`)
	if resp.StatusCode != http.StatusTooManyRequests || errorCode(t, resp) != api.ErrExceedsCapacity {
		t.Fatalf("expected 429 exceeds_capacity, got %d", resp.StatusCode)
	}
}

func TestUnknownReserveMode(t *testing.T) {
	pool := routing.NewPool([]config.BackendConfig{{ID: "b0", URL: "http://127.0.0.1:1"}})
	policy, err := routing.NewPolicy("round_robin")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Gateway{ID: "gw-test", FailMode: "fail_closed", GatewayCount: 1, ReserveMode: "median"}
	if _, err := New(cfg, bigQuota, pool, policy, ratelimit.Noop{}); err == nil {
		t.Fatal("expected an error for an unknown reserve mode")
	}
}
