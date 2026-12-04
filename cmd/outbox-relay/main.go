package main

import (
	"context"
	"log"
	"time"

	"webhook-delivery-service/internal/env"
	"webhook-delivery-service/internal/poll"
	"webhook-delivery-service/internal/relay"
	"webhook-delivery-service/internal/sqlite"
)

// main polls the outbox until the process is signaled to stop.
func main() {
	ctx, stop := poll.Context()
	defer stop()

	db, path, err := sqlite.OpenApp()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	chunk, err := env.Int("OUTBOX_CHUNK", 100)
	if err != nil {
		log.Fatal(err)
	}
	interval, err := env.Duration("OUTBOX_POLL_INTERVAL", time.Second)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("relaying %s in chunks of %d", path, chunk)

	poll.Run(ctx, interval, func(ctx context.Context) bool {
		n, err := relay.Poll(ctx, db, chunk)
		if err != nil {
			log.Printf("relay: %v", err)
			return false
		}
		if n > 0 {
			log.Printf("registered deliveries for %d outbox records", n)
		}
		return n == chunk
	})
}
