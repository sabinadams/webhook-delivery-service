package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"webhook-delivery-service/internal/relay"
	"webhook-delivery-service/internal/sqlite"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	appPath, err := sqlite.AppPath()
	if err != nil {
		log.Fatal(err)
	}
	deliveryPath, err := sqlite.DeliveryPath()
	if err != nil {
		log.Fatal(err)
	}
	appDB, err := sqlite.Open(appPath)
	if err != nil {
		log.Fatal(err)
	}
	defer appDB.Close()
	deliveryDB, err := sqlite.Open(deliveryPath)
	if err != nil {
		log.Fatal(err)
	}
	defer deliveryDB.Close()

	chunk := envInt("OUTBOX_CHUNK", 100)
	interval := envDuration("OUTBOX_POLL_INTERVAL", time.Second)
	log.Printf("relaying %s to %s in chunks of %d", appPath, deliveryPath, chunk)

	for {
		n, err := relay.Poll(ctx, appDB, deliveryDB, chunk)
		if err != nil {
			log.Printf("relay: %v", err)
		} else if n > 0 {
			log.Printf("registered deliveries for %d outbox records", n)
		}
		if n == chunk {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

func envInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		log.Fatalf("%s must be a positive integer", key)
	}
	return n
}

func envDuration(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		log.Fatalf("%s must be a positive duration", key)
	}
	return d
}
