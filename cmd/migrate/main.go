package main

import (
	"log"
	"os"

	"webhook-delivery-service/internal/migrate"
	"webhook-delivery-service/internal/sqlite"
)

// main applies database migrations. up runs every pending migration, and down reverts the latest one.
func main() {
	direction := "up"
	if len(os.Args) > 1 {
		direction = os.Args[1]
	}
	if (direction != "up" && direction != "down") || len(os.Args) > 2 {
		log.Fatal("usage: go run ./cmd/migrate [up|down]")
	}

	dbPath, err := sqlite.AppPath()
	if err != nil {
		log.Fatal(err)
	}
	version, dirty, err := migrate.Apply(direction, dbPath)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("database %s at version %d (dirty=%v)", dbPath, version, dirty)
}
