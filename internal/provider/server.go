package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/nishamurthy-22/TokenGate/internal/api"
)

// Server translates TokenGate backend requests to an OpenAI-compatible API.
type Server struct {
	cfg    Config
	client *http.Client
}

type providerRequest struct {
	Model         string        `json:"model"`
	Messages      []api.Message `json:"messages"`
	MaxTokens     int           `json:"max_tokens"`
	Stream        bool          `json:"stream"`
	StreamOptions streamOptions `json:"stream_options"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type providerChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage,omitempty"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// NewServer creates a provider adapter. A nil client uses a safe default.
func NewServer(cfg Config, client *http.Client) *Server {
	if client == nil {
		client = &http.Client{Timeout: cfg.RequestTimeout}
	}
	return &Server{cfg: cfg, client: client}
}

// Handler exposes the TokenGate backend API and health endpoints.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/chat/completions", s.handleCompletion)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set(api.HeaderBackendID, s.cfg.ID)
	_, _ = io.WriteString(w, "ok")
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.BaseURL+"/models", nil)
	if err != nil {
		http.Error(w, "provider readiness request failed", http.StatusServiceUnavailable)
		return
	}
	s.authorize(req)
	resp, err := s.client.Do(req)
	if err != nil {
		http.Error(w, "provider unavailable", http.StatusServiceUnavailable)
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		http.Error(w, "provider is not ready", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set(api.HeaderBackendID, s.cfg.ID)
	_, _ = io.WriteString(w, "ready")
}

func (s *Server) handleCompletion(w http.ResponseWriter, r *http.Request) {
	var incoming api.ChatRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&incoming); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.ErrBadRequest, "invalid JSON body")
		return
	}
	if err := incoming.Normalize(); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.ErrBadRequest, err.Error())
		return
	}

	payload, err := json.Marshal(providerRequest{
		Model:         s.cfg.Model,
		Messages:      incoming.Messages,
		MaxTokens:     incoming.MaxTokens,
		Stream:        true,
		StreamOptions: streamOptions{IncludeUsage: true},
	})
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, api.ErrBackendError, "could not encode provider request")
		return
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, s.cfg.BaseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, api.ErrBackendError, "could not create provider request")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	s.authorize(req)

	resp, err := s.client.Do(req)
	if err != nil {
		api.WriteError(w, http.StatusBadGateway, api.ErrBackendError, "provider request failed: "+err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := providerErrorMessage(resp.Body, resp.StatusCode)
		api.WriteError(w, http.StatusBadGateway, api.ErrBackendError, message)
		return
	}

	w.Header().Set(api.HeaderBackendID, s.cfg.ID)
	api.SetSSEHeaders(w.Header())
	reader := api.NewEventReader(resp.Body)
	usage := api.Usage{PromptTokens: incoming.EstimatePromptTokens()}
	usageReceived := false
	completionChars := 0
	index := 0
	started := false

	for {
		data, readErr := reader.Next()
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				s.writeFinal(w, usage, usageReceived, completionChars)
				return
			}
			s.writeStreamError(w, started, readErr, usage, usageReceived, completionChars)
			return
		}
		if string(data) == "[DONE]" {
			s.writeFinal(w, usage, usageReceived, completionChars)
			return
		}

		var chunk providerChunk
		if err := json.Unmarshal(data, &chunk); err != nil {
			s.writeStreamError(w, started, fmt.Errorf("invalid provider event: %w", err), usage, usageReceived, completionChars)
			return
		}
		if chunk.Error != nil {
			s.writeStreamError(w, started, errors.New(chunk.Error.Message), usage, usageReceived, completionChars)
			return
		}
		if chunk.Usage != nil {
			usage.PromptTokens = chunk.Usage.PromptTokens
			usage.CompletionTokens = chunk.Usage.CompletionTokens
			usageReceived = true
		}
		for _, choice := range chunk.Choices {
			if choice.Delta.Content == "" {
				continue
			}
			started = true
			completionChars += len(choice.Delta.Content)
			if err := api.WriteEvent(w, api.TokenEvent{Token: choice.Delta.Content, Index: index}); err != nil {
				return
			}
			index++
		}
	}
}

func (s *Server) authorize(req *http.Request) {
	if s.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+s.cfg.APIKey)
	}
}

func (s *Server) writeFinal(w http.ResponseWriter, usage api.Usage, exact bool, completionChars int) {
	if !exact {
		usage = estimatedUsage(usage, completionChars)
	}
	_ = api.WriteEvent(w, api.FinalEvent{Done: true, Usage: usage})
}

func (s *Server) writeStreamError(w http.ResponseWriter, started bool, err error, usage api.Usage, exact bool, completionChars int) {
	if !started {
		api.WriteError(w, http.StatusBadGateway, api.ErrBackendError, err.Error())
		return
	}
	if !exact {
		usage = estimatedUsage(usage, completionChars)
	}
	_ = api.WriteEvent(w, api.FinalEvent{Done: true, Error: api.ErrBackendError, Usage: usage})
}

func estimatedUsage(usage api.Usage, completionChars int) api.Usage {
	usage.CompletionTokens = (completionChars + 3) / 4
	return usage
}

func providerErrorMessage(r io.Reader, status int) string {
	body, _ := io.ReadAll(io.LimitReader(r, 64<<10))
	message := strings.TrimSpace(string(body))
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Error.Message != "" {
		message = parsed.Error.Message
	}
	if message == "" {
		message = http.StatusText(status)
	}
	return fmt.Sprintf("provider returned status %d: %s", status, message)
}
