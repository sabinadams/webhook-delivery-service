package main

import (
	"log"
	"net/http"
	"os"

	"webhook-delivery-service/internal/api"
	"webhook-delivery-service/internal/sqlite"
)

func main() {
	addr := ":8080"
	if v := os.Getenv("ADDR"); v != "" {
		addr = v
	}

	appPath, err := sqlite.AppPath()
	if err != nil {
		log.Fatal(err)
	}
	db, err := sqlite.Open(appPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	log.Printf("listening on %s", addr)
	if err := http.ListenAndServe(addr, api.NewServer(db)); err != nil {
		log.Fatal(err)
	}
}
