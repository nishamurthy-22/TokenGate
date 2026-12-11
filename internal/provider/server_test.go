package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nishamurthy-22/TokenGate/internal/api"
)

func testAdapter(t *testing.T, upstream http.Handler) (*httptest.Server, *httptest.Server) {
	t.Helper()
	provider := httptest.NewServer(upstream)
	adapter := httptest.NewServer(NewServer(Config{
		ID:             "test-provider",
		Port:           "9000",
		BaseURL:        provider.URL + "/v1",
		Model:          "test-model",
		APIKey:         "secret",
		RequestTimeout: time.Second,
	}, provider.Client()).Handler())
	t.Cleanup(adapter.Close)
	t.Cleanup(provider.Close)
	return adapter, provider
}

func TestAdapterStreamsContentAndUsage(t *testing.T) {
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Fatalf("missing provider authorization")
		}
		var request providerRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.Model != "test-model" || !request.Stream || !request.StreamOptions.IncludeUsage {
			t.Fatalf("unexpected request %+v", request)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hel\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"lo world\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":4,\"completion_tokens\":2}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	adapter, _ := testAdapter(t, upstream)

	resp, err := http.Post(adapter.URL+"/v1/chat/completions", "application/json",
		strings.NewReader(`{"messages":[{"role":"user","content":"hello"}],"max_tokens":20}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	reader := api.NewEventReader(resp.Body)
	var content strings.Builder
	for {
		data, err := reader.Next()
		if err != nil {
			t.Fatal(err)
		}
		var event api.StreamEvent
		if err := json.Unmarshal(data, &event); err != nil {
			t.Fatal(err)
		}
		if event.Done {
			if content.String() != "Hello world" {
				t.Fatalf("content %q", content.String())
			}
			if event.Usage == nil || event.Usage.PromptTokens != 4 || event.Usage.CompletionTokens != 2 {
				t.Fatalf("usage %+v", event.Usage)
			}
			return
		}
		content.WriteString(event.Token)
	}
}

func TestAdapterForwardsProviderFailure(t *testing.T) {
	adapter, _ := testAdapter(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"message":"model not found"}}`)
	}))
	resp, err := http.Post(adapter.URL+"/v1/chat/completions", "application/json",
		strings.NewReader(`{"messages":[{"role":"user","content":"hello"}],"max_tokens":20}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var body api.ErrorBody
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Error != api.ErrBackendError || !strings.Contains(body.Message, "model not found") {
		t.Fatalf("unexpected error %+v", body)
	}
}

func TestReadyChecksProviderModels(t *testing.T) {
	adapter, _ := testAdapter(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	resp, err := http.Get(adapter.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
}
