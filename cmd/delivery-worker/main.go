package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"webhook-delivery-service/internal/delivery"
	"webhook-delivery-service/internal/env"
	"webhook-delivery-service/internal/poll"
	"webhook-delivery-service/internal/sqlite"
)

// main polls the delivery queue until the process is signaled to stop.
func main() {
	ctx, stop := poll.Context()
	defer stop()

	db, path, err := sqlite.OpenApp()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	cfg := delivery.Config{
		Chunk:        mustInt("DELIVERY_CHUNK", 20),
		MaxAttempts:  mustInt("DELIVERY_MAX_ATTEMPTS", 5),
		BaseBackoff:  mustDuration("DELIVERY_BACKOFF", time.Second),
		MaxBackoff:   mustDuration("DELIVERY_MAX_BACKOFF", time.Minute),
		ClaimTimeout: mustDuration("DELIVERY_CLAIM_TIMEOUT", 30*time.Second),
		LoopbackHost: strings.TrimSpace(os.Getenv("DELIVERY_LOOPBACK_HOST")),
	}
	if cfg.MaxBackoff < cfg.BaseBackoff {
		log.Fatal("DELIVERY_MAX_BACKOFF must be at least DELIVERY_BACKOFF")
	}
	interval := mustDuration("DELIVERY_POLL_INTERVAL", time.Second)
	client := &http.Client{
		Timeout: mustDuration("DELIVERY_TIMEOUT", 10*time.Second),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	log.Printf("delivering webhooks from %s in chunks of %d", path, cfg.Chunk)

	poll.Run(ctx, interval, func(ctx context.Context) bool {
		result, err := delivery.Poll(ctx, db, client, cfg)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("delivery: %v", err)
			}
			return false
		}
		worked := result.Delivered + result.Retried + len(result.Dead)
		if worked > 0 {
			log.Printf("delivered %d, retrying %d, dead %v", result.Delivered, result.Retried, result.Dead)
		}
		return worked == cfg.Chunk
	})
}

// mustInt reads a positive integer from the environment or exits.
func mustInt(key string, fallback int) int {
	n, err := env.Int(key, fallback)
	if err != nil {
		log.Fatal(err)
	}
	return n
}

// mustDuration reads a positive duration from the environment or exits.
func mustDuration(key string, fallback time.Duration) time.Duration {
	d, err := env.Duration(key, fallback)
	if err != nil {
		log.Fatal(err)
	}
	return d
}
