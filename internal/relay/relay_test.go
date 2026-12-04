package relay_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/sqlite"
	_ "github.com/golang-migrate/migrate/v4/source/file"

	"webhook-delivery-service/internal/relay"
	"webhook-delivery-service/internal/sqlite"
)

func TestPollRegistersOneDeliveryPerWebhook(t *testing.T) {
	app, delivery := openDatabases(t)
	mustExec(t, app, `INSERT INTO users (email) VALUES ('ada@example.com')`)
	mustExec(t, app, `INSERT INTO webhooks (user_id, url, secret) VALUES (1, 'https://example.com/a', 'alpha'), (1, 'https://example.com/b', 'beta')`)
	mustExec(t, app, `INSERT INTO webhook_events (webhook_id, event) VALUES (1, 'user.updated'), (2, 'user.updated'), (2, 'user.created')`)
	mustExec(t, app, `INSERT INTO event_outbox (subject, payload) VALUES ('user.updated', '{"type":"user.updated","data":{"id":1,"email":"ada@example.com","created_at":"2026-12-04 00:00:00"}}')`)

	n, err := relay.Poll(context.Background(), app, delivery, 10)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("processed = %d", n)
	}

	var deliveries int
	if err := delivery.QueryRow(`SELECT COUNT(*) FROM deliveries WHERE outbox_id = 1 AND status = 'pending'`).Scan(&deliveries); err != nil {
		t.Fatal(err)
	}
	if deliveries != 2 {
		t.Fatalf("deliveries = %d", deliveries)
	}
	var published int
	if err := app.QueryRow(`SELECT COUNT(*) FROM event_outbox WHERE published_at IS NOT NULL`).Scan(&published); err != nil {
		t.Fatal(err)
	}
	if published != 1 {
		t.Fatalf("published = %d", published)
	}

	n, err = relay.Poll(context.Background(), app, delivery, 10)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("second poll processed = %d", n)
	}
	if err := delivery.QueryRow(`SELECT COUNT(*) FROM deliveries`).Scan(&deliveries); err != nil {
		t.Fatal(err)
	}
	if deliveries != 2 {
		t.Fatalf("deliveries after retry = %d", deliveries)
	}
}

func TestPollUsesChunkSizeAndDeleteSnapshot(t *testing.T) {
	app, delivery := openDatabases(t)
	mustExec(t, app, `INSERT INTO users (email) VALUES ('ada@example.com'), ('grace@example.com')`)
	mustExec(t, app, `INSERT INTO webhooks (user_id, url, secret) VALUES (1, 'https://example.com/a', 'alpha'), (1, 'https://example.com/updated-only', 'delta')`)
	mustExec(t, app, `INSERT INTO webhook_events (webhook_id, event) VALUES (1, 'user.created'), (2, 'user.updated')`)
	mustExec(t, app, `
		INSERT INTO event_outbox (subject, payload) VALUES
		('user.created', '{"type":"user.created","data":{"id":1,"email":"ada@example.com","created_at":"2026-12-04 00:00:00"}}'),
		('user.deleted', '{"type":"user.deleted","data":{"id":2,"email":"grace@example.com","created_at":"2026-12-04 00:00:00"},"webhooks":[{"id":9,"user_id":2,"url":"https://example.com/gone","secret":"gamma"}]}'),
		('user.updated', '{"type":"user.updated","data":{"id":1,"email":"ada@example.com","created_at":"2026-12-04 00:00:00"}}')
	`)

	n, err := relay.Poll(context.Background(), app, delivery, 2)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("first chunk = %d", n)
	}

	var urls string
	if err := delivery.QueryRow(`SELECT GROUP_CONCAT(url, ',') FROM deliveries`).Scan(&urls); err != nil {
		t.Fatal(err)
	}
	if urls != "https://example.com/a,https://example.com/gone" && urls != "https://example.com/gone,https://example.com/a" {
		t.Fatalf("urls = %s", urls)
	}

	n, err = relay.Poll(context.Background(), app, delivery, 2)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("second chunk = %d", n)
	}
	var pending int
	if err := delivery.QueryRow(`SELECT COUNT(*) FROM deliveries WHERE subject = 'user.updated'`).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != 1 {
		t.Fatalf("updated deliveries = %d", pending)
	}
	var updatedURL string
	if err := delivery.QueryRow(`SELECT url FROM deliveries WHERE subject = 'user.updated'`).Scan(&updatedURL); err != nil {
		t.Fatal(err)
	}
	if updatedURL != "https://example.com/updated-only" {
		t.Fatalf("updated url = %s", updatedURL)
	}
}

func openDatabases(t *testing.T) (app, delivery *sql.DB) {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..", "db")
	dir := t.TempDir()
	appPath := filepath.Join(dir, "app.db")
	deliveryPath := filepath.Join(dir, "delivery.db")
	applyMigrations(t, appPath, filepath.Join(root, "app", "migrations"))
	applyMigrations(t, deliveryPath, filepath.Join(root, "delivery", "migrations"))

	app, err := sqlite.Open(appPath)
	if err != nil {
		t.Fatal(err)
	}
	delivery, err = sqlite.Open(deliveryPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		app.Close()
		delivery.Close()
	})
	return app, delivery
}

func applyMigrations(t *testing.T, dbPath, migrations string) {
	t.Helper()
	m, err := migrate.New("file://"+migrations, "sqlite://"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	if srcErr, dbErr := m.Close(); srcErr != nil || dbErr != nil {
		t.Fatalf("close migrate: source=%v database=%v", srcErr, dbErr)
	}
}

func mustExec(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
}
