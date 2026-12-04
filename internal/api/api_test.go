package api_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"webhook-delivery-service/internal/api"
	"webhook-delivery-service/internal/migrate"
)

type user struct {
	ID        int64  `json:"id"`
	Email     string `json:"email"`
	CreatedAt string `json:"created_at"`
}

type webhook struct {
	ID        int64  `json:"id"`
	UserID    int64  `json:"user_id"`
	URL       string `json:"url"`
	Secret    string `json:"secret"`
	CreatedAt string `json:"created_at"`
}

type errorBody struct {
	Error string `json:"error"`
}

type delivery struct {
	ID        int64           `json:"id"`
	Subject   string          `json:"subject"`
	Status    string          `json:"status"`
	Attempts  int             `json:"attempts"`
	LastError string          `json:"last_error"`
	Payload   json.RawMessage `json:"payload"`
}

func TestUsersAndWebhooks(t *testing.T) {
	h, db := newTestServer(t)

	created := request[user](t, h, http.MethodPost, "/users", map[string]string{
		"email": "ada@example.com",
	}, http.StatusCreated)
	if created.ID == 0 || created.Email != "ada@example.com" || created.CreatedAt == "" {
		t.Fatalf("created user = %+v", created)
	}
	assertOutbox(t, db, api.UserCreated, created)

	conflict := request[errorBody](t, h, http.MethodPost, "/users", map[string]string{
		"email": "ada@example.com",
	}, http.StatusConflict)
	if conflict.Error != "email already exists" {
		t.Fatalf("conflict = %+v", conflict)
	}

	invalid := request[errorBody](t, h, http.MethodPost, "/users", map[string]string{
		"email": "not-an-email",
	}, http.StatusBadRequest)
	if invalid.Error != "invalid email" {
		t.Fatalf("invalid = %+v", invalid)
	}
	if got := outboxCount(t, db); got != 1 {
		t.Fatalf("outbox rows after rejected creates = %d", got)
	}

	got := request[user](t, h, http.MethodGet, "/users/1", nil, http.StatusOK)
	if got.Email != "ada@example.com" {
		t.Fatalf("get user = %+v", got)
	}

	missing := request[errorBody](t, h, http.MethodGet, "/users/99", nil, http.StatusNotFound)
	if missing.Error != "user not found" {
		t.Fatalf("missing user = %+v", missing)
	}

	listed := request[[]user](t, h, http.MethodGet, "/users", nil, http.StatusOK)
	if len(listed) != 1 || listed[0].ID != created.ID {
		t.Fatalf("list users = %+v", listed)
	}
	if got := outboxCount(t, db); got != 1 {
		t.Fatalf("outbox rows after reads = %d", got)
	}

	updated := request[user](t, h, http.MethodPut, "/users/1", map[string]string{
		"email": "ada@lovelace.dev",
	}, http.StatusOK)
	if updated.Email != "ada@lovelace.dev" || updated.CreatedAt != created.CreatedAt {
		t.Fatalf("updated user = %+v", updated)
	}
	assertOutbox(t, db, api.UserUpdated, updated)

	missingEvents := request[errorBody](t, h, http.MethodPost, "/webhooks", map[string]any{
		"user_id": created.ID,
		"url":     "https://example.com/hooks/orders",
		"secret":  "topsecret",
	}, http.StatusBadRequest)
	if missingEvents.Error != "events is required" {
		t.Fatalf("missing events = %+v", missingEvents)
	}

	hook := request[webhook](t, h, http.MethodPost, "/webhooks", map[string]any{
		"user_id": created.ID,
		"url":     "https://example.com/hooks/orders",
		"secret":  "topsecret",
		"events":  []string{"user.deleted", "user.created"},
	}, http.StatusCreated)
	if hook.UserID != created.ID || hook.URL != "https://example.com/hooks/orders" || hook.Secret != "topsecret" {
		t.Fatalf("created webhook = %+v", hook)
	}

	orphan := request[errorBody](t, h, http.MethodPost, "/webhooks", map[string]any{
		"user_id": 99,
		"url":     "https://example.com/hooks/missing",
		"secret":  "topsecret",
		"events":  []string{"user.created"},
	}, http.StatusBadRequest)
	if orphan.Error != "user not found" {
		t.Fatalf("orphan webhook = %+v", orphan)
	}

	gotHook := request[webhook](t, h, http.MethodGet, "/webhooks/1", nil, http.StatusOK)
	if gotHook.ID != hook.ID {
		t.Fatalf("get webhook = %+v", gotHook)
	}

	hooks := request[[]webhook](t, h, http.MethodGet, "/webhooks", nil, http.StatusOK)
	if len(hooks) != 1 {
		t.Fatalf("list webhooks = %+v", hooks)
	}

	changed := request[webhook](t, h, http.MethodPut, "/webhooks/1", map[string]any{
		"user_id": created.ID,
		"url":     "https://example.com/hooks/billing",
		"secret":  "newsecret",
		"events":  []string{"user.updated"},
	}, http.StatusOK)
	if changed.URL != "https://example.com/hooks/billing" || changed.Secret != "newsecret" || changed.CreatedAt != hook.CreatedAt {
		t.Fatalf("updated webhook = %+v", changed)
	}

	request[struct{}](t, h, http.MethodDelete, "/webhooks/1", nil, http.StatusNoContent)
	request[errorBody](t, h, http.MethodGet, "/webhooks/1", nil, http.StatusNotFound)

	hook = request[webhook](t, h, http.MethodPost, "/webhooks", map[string]any{
		"user_id": created.ID,
		"url":     "https://example.com/hooks/orders",
		"secret":  "topsecret",
		"events":  []string{"user.deleted"},
	}, http.StatusCreated)

	if got := outboxCount(t, db); got != 2 {
		t.Fatalf("outbox rows before user delete = %d", got)
	}
	request[struct{}](t, h, http.MethodDelete, "/users/1", nil, http.StatusNoContent)
	assertOutbox(t, db, api.UserDeleted, updated)
	request[errorBody](t, h, http.MethodGet, "/users/1", nil, http.StatusNotFound)
	request[errorBody](t, h, http.MethodGet, "/webhooks/"+strconv.FormatInt(hook.ID, 10), nil, http.StatusNotFound)

	emptyUsers := request[[]user](t, h, http.MethodGet, "/users", nil, http.StatusOK)
	if len(emptyUsers) != 0 {
		t.Fatalf("users after delete = %+v", emptyUsers)
	}
	emptyHooks := request[[]webhook](t, h, http.MethodGet, "/webhooks", nil, http.StatusOK)
	if len(emptyHooks) != 0 {
		t.Fatalf("webhooks after user delete = %+v", emptyHooks)
	}
}

func newTestServer(t *testing.T) (http.Handler, *sql.DB) {
	t.Helper()
	db, err := migrate.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return api.NewServer(db), db
}

type storedEvent struct {
	Type string `json:"type"`
	Data user   `json:"data"`
}

func TestListDeliveries(t *testing.T) {
	h, db := newTestServer(t)
	empty := request[[]delivery](t, h, http.MethodGet, "/deliveries", nil, http.StatusOK)
	if len(empty) != 0 {
		t.Fatalf("empty list = %+v", empty)
	}

	body := `{"type":"user.updated","data":{"id":1,"email":"ada@example.com"}}`
	if _, err := db.Exec(`
		INSERT INTO deliveries (outbox_id, webhook_id, user_id, url, secret, subject, payload, status, attempts, last_error)
		VALUES (1, 1, 1, 'http://127.0.0.1:8089/session', 'secret', 'user.updated', ?, 'dead', 5, 'dial tcp')
	`, body); err != nil {
		t.Fatal(err)
	}

	listed := request[[]delivery](t, h, http.MethodGet, "/deliveries", nil, http.StatusOK)
	if len(listed) != 1 {
		t.Fatalf("list = %+v", listed)
	}
	got := listed[0]
	if got.Subject != "user.updated" || got.Status != "dead" || got.Attempts != 5 || got.LastError != "dial tcp" {
		t.Fatalf("delivery = %+v", got)
	}
	if string(got.Payload) != body {
		t.Fatalf("payload = %s", got.Payload)
	}
}

func assertOutbox(t *testing.T, db *sql.DB, eventType string, want user) {
	t.Helper()
	var subject, payload string
	var published sql.NullString
	err := db.QueryRow(`
		SELECT subject, payload, published_at FROM event_outbox ORDER BY id DESC LIMIT 1
	`).Scan(&subject, &payload, &published)
	if err != nil {
		t.Fatal(err)
	}
	var event storedEvent
	if err := json.Unmarshal([]byte(payload), &event); err != nil {
		t.Fatal(err)
	}
	if subject != eventType || event.Type != eventType || event.Data != want || published.Valid {
		t.Fatalf("outbox = subject %s event %+v published %v, want %s %+v", subject, event, published.Valid, eventType, want)
	}
}

func outboxCount(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM event_outbox`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func request[T any](t *testing.T, h http.Handler, method, path string, body any, want int) T {
	t.Helper()

	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rdr)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s %s: status = %d, body = %s", method, path, rec.Code, rec.Body.String())
	}

	var out T
	if want == http.StatusNoContent {
		return out
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: decode %s: %v", method, path, rec.Body.String(), err)
	}
	return out
}
