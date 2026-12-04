package delivery

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"webhook-delivery-service/internal/migrate"
)

func TestPollDeliversAndSigns(t *testing.T) {
	db := openDatabase(t)
	var gotBody, gotSig, gotEvent, gotID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		gotSig = r.Header.Get("X-Webhook-Signature")
		gotEvent = r.Header.Get("X-Webhook-Event")
		gotID = r.Header.Get("X-Webhook-Id")
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)

	insertDelivery(t, db, 1, server.URL, `{"type":"user.created"}`)
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	result, err := Poll(context.Background(), db, server.Client(), testConfig(now))
	if err != nil {
		t.Fatal(err)
	}
	if result.Delivered != 1 || result.Retried != 0 || len(result.Dead) != 0 {
		t.Fatalf("result = %+v", result)
	}
	if gotBody != `{"type":"user.created"}` || gotEvent != "user.created" || gotID != "1" {
		t.Fatalf("request body=%s event=%s id=%s", gotBody, gotEvent, gotID)
	}
	if gotSig != sign("topsecret", gotBody) {
		t.Fatalf("signature = %s", gotSig)
	}

	var status, deliveredAt string
	var attempts int
	if err := db.QueryRow(`SELECT status, attempts, delivered_at FROM deliveries WHERE id = 1`).Scan(&status, &attempts, &deliveredAt); err != nil {
		t.Fatal(err)
	}
	if status != "delivered" || attempts != 1 || deliveredAt == "" {
		t.Fatalf("status=%s attempts=%d delivered_at=%s", status, attempts, deliveredAt)
	}
}

func TestPollRetriesWithJitterThenDeadLetters(t *testing.T) {
	db := openDatabase(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	insertDelivery(t, db, 1, server.URL, `{"type":"user.updated"}`)

	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	cfg := testConfig(now)
	cfg.MaxAttempts = 3
	cfg.BaseBackoff = time.Second
	cfg.MaxBackoff = 8 * time.Second

	result, err := Poll(context.Background(), db, server.Client(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if result.Retried != 1 || result.Delivered != 0 {
		t.Fatalf("first result = %+v", result)
	}
	var status, nextAt, lastError string
	var attempts int
	if err := db.QueryRow(`SELECT status, attempts, next_attempt_at, last_error FROM deliveries WHERE id = 1`).Scan(&status, &attempts, &nextAt, &lastError); err != nil {
		t.Fatal(err)
	}
	if status != "pending" || attempts != 1 {
		t.Fatalf("status=%s attempts=%d", status, attempts)
	}
	if lastError != "http 500: nope" {
		t.Fatalf("last_error = %q", lastError)
	}
	next, err := time.ParseInLocation(sqliteTimeLayout, nextAt, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	wait := next.Sub(now)
	if wait < 500*time.Millisecond || wait > time.Second {
		t.Fatalf("retry wait = %s", wait)
	}

	now = now.Add(time.Hour)
	cfg.Now = func() time.Time { return now }
	if _, err := Poll(context.Background(), db, server.Client(), cfg); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	cfg.Now = func() time.Time { return now }
	result, err = Poll(context.Background(), db, server.Client(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if result.Delivered != 0 || result.Retried != 0 || len(result.Dead) != 1 || result.Dead[0] != 1 {
		t.Fatalf("final result = %+v", result)
	}

	if err := db.QueryRow(`SELECT status, attempts FROM deliveries WHERE id = 1`).Scan(&status, &attempts); err != nil {
		t.Fatal(err)
	}
	if status != "dead" || attempts != 3 {
		t.Fatalf("status=%s attempts=%d", status, attempts)
	}
	var deadAttempts int
	var deadPayload, deadError string
	if err := db.QueryRow(`SELECT attempts, payload, last_error FROM delivery_dead_letters WHERE delivery_id = 1`).Scan(&deadAttempts, &deadPayload, &deadError); err != nil {
		t.Fatal(err)
	}
	if deadAttempts != 3 || deadPayload != `{"type":"user.updated"}` || deadError != "http 500: nope" {
		t.Fatalf("dead letter attempts=%d payload=%s error=%s", deadAttempts, deadPayload, deadError)
	}
}

func TestPollReclaimsStaleClaim(t *testing.T) {
	db := openDatabase(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	if _, err := db.Exec(`
		INSERT INTO deliveries (outbox_id, webhook_id, user_id, url, secret, subject, payload, status, attempts, claimed_at)
		VALUES (1, 1, 1, ?, 'topsecret', 'user.created', '{}', 'delivering', 1, ?)
	`, server.URL, sqliteTime(now.Add(-2*time.Minute))); err != nil {
		t.Fatal(err)
	}

	result, err := Poll(context.Background(), db, server.Client(), testConfig(now))
	if err != nil {
		t.Fatal(err)
	}
	if result.Delivered != 1 {
		t.Fatalf("result = %+v", result)
	}
	var status string
	var attempts int
	if err := db.QueryRow(`SELECT status, attempts FROM deliveries WHERE id = 1`).Scan(&status, &attempts); err != nil {
		t.Fatal(err)
	}
	if status != "delivered" || attempts != 2 {
		t.Fatalf("status=%s attempts=%d", status, attempts)
	}
}

func TestPollClaimsOnlyTheChunk(t *testing.T) {
	db := openDatabase(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(server.Close)
	for i := 1; i <= 3; i++ {
		insertDelivery(t, db, int64(i), server.URL, `{}`)
	}
	cfg := testConfig(time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	cfg.Chunk = 2
	result, err := Poll(context.Background(), db, server.Client(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if result.Delivered != 2 {
		t.Fatalf("delivered = %d", result.Delivered)
	}
	var pending int
	if err := db.QueryRow(`SELECT COUNT(*) FROM deliveries WHERE status = 'pending'`).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != 1 {
		t.Fatalf("pending = %d", pending)
	}
}

func TestBackoffStaysWithinEqualJitter(t *testing.T) {
	cfg := Config{
		BaseBackoff: time.Second,
		MaxBackoff:  8 * time.Second,
		Rand:        rand.New(rand.NewPCG(1, 2)),
	}
	for i := 0; i < 200; i++ {
		wait := cfg.backoff(1)
		if wait < 500*time.Millisecond || wait > time.Second {
			t.Fatalf("attempt 1 wait = %s", wait)
		}
	}
	for i := 0; i < 200; i++ {
		wait := cfg.backoff(10)
		if wait < 4*time.Second || wait > 8*time.Second {
			t.Fatalf("capped wait = %s", wait)
		}
	}
}

func TestRewriteLoopback(t *testing.T) {
	got, err := rewriteLoopback("http://127.0.0.1:8089/495d07e2/hook", "host.docker.internal")
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://host.docker.internal:8089/495d07e2/hook" {
		t.Fatalf("loopback = %s", got)
	}
	got, err = rewriteLoopback("http://webhook-tester:8080/ada", "host.docker.internal")
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://webhook-tester:8080/ada" {
		t.Fatalf("other host = %s", got)
	}
	got, err = rewriteLoopback("http://localhost:8089/s", "")
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://localhost:8089/s" {
		t.Fatalf("unset host = %s", got)
	}
}

func TestPollRewritesLoopbackToTheServer(t *testing.T) {
	db := openDatabase(t)
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	insertDelivery(t, db, 1, "http://127.0.0.1:"+parsed.Port()+"/captured", `{"ok":true}`)
	cfg := testConfig(time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	cfg.LoopbackHost = parsed.Hostname()

	result, err := Poll(context.Background(), db, server.Client(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if result.Delivered != 1 || path != "/captured" {
		t.Fatalf("result=%+v path=%s", result, path)
	}
}

func testConfig(now time.Time) Config {
	return Config{
		Chunk:        10,
		MaxAttempts:  5,
		BaseBackoff:  time.Second,
		MaxBackoff:   time.Minute,
		ClaimTimeout: 30 * time.Second,
		Now:          func() time.Time { return now },
		Rand:         rand.New(rand.NewPCG(7, 11)),
	}
}

func sign(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func insertDelivery(t *testing.T, db *sql.DB, webhookID int64, url, payload string) {
	t.Helper()
	if _, err := db.Exec(`
		INSERT INTO deliveries (outbox_id, webhook_id, user_id, url, secret, subject, payload)
		VALUES (1, ?, 1, ?, 'topsecret', 'user.created', ?)
	`, webhookID, url, payload); err != nil {
		t.Fatal(err)
	}
}

func openDatabase(t *testing.T) *sql.DB {
	t.Helper()
	db, err := migrate.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}
