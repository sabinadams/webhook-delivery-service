package main

import (
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"webhook-delivery-service/internal/sqlite"
)

// sessionID is the webhook-tester session Compose captures. The UI is
// http://127.0.0.1:8089/s/<sessionID>.
const sessionID = "11111111-2222-3333-4444-555555555555"

type fixture struct {
	email  string
	secret string
	path   string
	events []string
}

var fixtures = []fixture{
	{email: "ada@example.com", secret: "ada-secret", path: "ada", events: []string{"user.created", "user.deleted", "user.updated"}},
	{email: "grace@example.com", secret: "grace-secret", path: "grace", events: []string{"user.created"}},
	{email: "alan@example.com", secret: "alan-secret", path: "alan", events: []string{"user.deleted", "user.updated"}},
}

// main inserts the fixture users and webhooks. It does not write outbox rows.
func main() {
	reset := flag.Bool("reset", false, "delete the fixture users before inserting them")
	flag.Parse()

	db, path, err := sqlite.OpenApp()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	sink := strings.TrimRight(os.Getenv("WEBHOOK_SINK_URL"), "/")
	if sink == "" {
		sink = "http://webhook-tester:8080/" + sessionID
	}

	if *reset {
		if err := deleteFixtures(db); err != nil {
			log.Fatal(err)
		}
	}
	if err := seed(db, sink); err != nil {
		log.Fatal(err)
	}
	log.Printf("seeded %s", path)
	log.Printf("view requests at http://127.0.0.1:8089/s/%s", sessionID)
}

// deleteFixtures removes the fixture users. Their webhooks cascade with them.
func deleteFixtures(db *sql.DB) error {
	for _, fixture := range fixtures {
		if _, err := db.Exec(`DELETE FROM users WHERE email = ?`, fixture.email); err != nil {
			return err
		}
	}
	return nil
}

// seed inserts each fixture user and one webhook when they are not already present.
func seed(db *sql.DB, sink string) error {
	var ready int
	err := db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&ready)
	if err != nil {
		return fmt.Errorf("migrate the database first: %w", err)
	}
	for _, fixture := range fixtures {
		if err := seedOne(db, sink, fixture); err != nil {
			return err
		}
	}
	return nil
}

// seedOne inserts one user and webhook, or leaves an existing email unchanged.
func seedOne(db *sql.DB, sink string, fixture fixture) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var userID int64
	err = tx.QueryRow(`SELECT id FROM users WHERE email = ?`, fixture.email).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRow(`INSERT INTO users (email) VALUES (?) RETURNING id`, fixture.email).Scan(&userID)
	}
	if err != nil {
		return err
	}

	url := sink + "/" + fixture.path
	var webhookID int64
	err = tx.QueryRow(`SELECT id FROM webhooks WHERE user_id = ? AND url = ?`, userID, url).Scan(&webhookID)
	switch {
	case err == nil:
		log.Printf("kept %s id=%d %s", fixture.email, userID, url)
	case errors.Is(err, sql.ErrNoRows):
		if err := tx.QueryRow(`
			INSERT INTO webhooks (user_id, url, secret) VALUES (?, ?, ?) RETURNING id
		`, userID, url, fixture.secret).Scan(&webhookID); err != nil {
			return err
		}
		for _, event := range fixture.events {
			if _, err := tx.Exec(`
				INSERT INTO webhook_events (webhook_id, event) VALUES (?, ?)
			`, webhookID, event); err != nil {
				return err
			}
		}
		log.Printf("inserted %s id=%d %s events=%s", fixture.email, userID, url, strings.Join(fixture.events, ","))
	default:
		return err
	}
	return tx.Commit()
}
