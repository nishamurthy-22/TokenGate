// Command provideradapter translates OpenAI-compatible streams into the
// internal TokenGate backend protocol.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/nishamurthy-22/TokenGate/internal/provider"
)

func main() {
	cfg := provider.ConfigFromEnv()
	if err := cfg.Validate(); err != nil {
		log.Fatalf("invalid provider config: %v", err)
	}
	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           provider.NewServer(cfg, nil).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		log.Printf("provider adapter %s on :%s model=%s base_url=%s", cfg.ID, cfg.Port, cfg.Model, cfg.BaseURL)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
