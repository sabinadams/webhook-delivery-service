package main

import (
	"log"
	"net/http"
	"os"

	"webhook-delivery-service/internal/api"
	"webhook-delivery-service/internal/sqlite"
)

// main opens the app database and serves the HTTP API.
func main() {
	addr := ":8080"
	if v := os.Getenv("ADDR"); v != "" {
		addr = v
	}

	db, path, err := sqlite.OpenApp()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	log.Printf("listening on %s with %s", addr, path)
	if err := http.ListenAndServe(addr, api.NewServer(db)); err != nil {
		log.Fatal(err)
	}
}
