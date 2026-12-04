package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

type webhook struct {
	ID        int64    `json:"id"`
	UserID    int64    `json:"user_id"`
	URL       string   `json:"url"`
	Secret    string   `json:"secret"`
	Events    []string `json:"events"`
	CreatedAt string   `json:"created_at"`
}

type webhookRequest struct {
	UserID int64    `json:"user_id"`
	URL    string   `json:"url"`
	Secret string   `json:"secret"`
	Events []string `json:"events"`
}

func (s *Server) createWebhook(w http.ResponseWriter, r *http.Request) {
	req, ok := s.readWebhook(w, r)
	if !ok {
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	defer tx.Rollback()

	hook, err := scanWebhook(tx.QueryRowContext(r.Context(), `
		INSERT INTO webhooks (user_id, url, secret) VALUES (?, ?, ?)
		RETURNING id, user_id, url, secret, created_at
	`, req.UserID, req.URL, req.Secret))
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	if err := replaceWebhookEvents(r.Context(), tx, hook.ID, req.Events); err != nil {
		s.writeDBError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		s.writeDBError(w, err)
		return
	}
	hook.Events = req.Events
	writeJSON(w, http.StatusCreated, hook)
}

func (s *Server) listWebhooks(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, user_id, url, secret, created_at FROM webhooks ORDER BY id
	`)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	defer rows.Close()

	hooks := []webhook{}
	for rows.Next() {
		hook, err := scanWebhook(rows)
		if err != nil {
			s.writeDBError(w, err)
			return
		}
		hooks = append(hooks, hook)
	}
	if err := rows.Err(); err != nil {
		s.writeDBError(w, err)
		return
	}
	if err := attachEvents(r.Context(), s.db, hooks); err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hooks)
}

func (s *Server) getWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	row := s.db.QueryRowContext(r.Context(), `
		SELECT id, user_id, url, secret, created_at FROM webhooks WHERE id = ?
	`, id)
	hook, err := scanWebhook(row)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "webhook not found")
		return
	}
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	hooks := []webhook{hook}
	if err := attachEvents(r.Context(), s.db, hooks); err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hooks[0])
}

func (s *Server) updateWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	req, ok := s.readWebhook(w, r)
	if !ok {
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	defer tx.Rollback()

	hook, err := scanWebhook(tx.QueryRowContext(r.Context(), `
		UPDATE webhooks SET user_id = ?, url = ?, secret = ? WHERE id = ?
		RETURNING id, user_id, url, secret, created_at
	`, req.UserID, req.URL, req.Secret, id))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "webhook not found")
		return
	}
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	if err := replaceWebhookEvents(r.Context(), tx, hook.ID, req.Events); err != nil {
		s.writeDBError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		s.writeDBError(w, err)
		return
	}
	hook.Events = req.Events
	writeJSON(w, http.StatusOK, hook)
}

func (s *Server) deleteWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	res, err := s.db.ExecContext(r.Context(), `DELETE FROM webhooks WHERE id = ?`, id)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	n, err := res.RowsAffected()
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, "webhook not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) readWebhook(w http.ResponseWriter, r *http.Request) (webhookRequest, bool) {
	var req webhookRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return webhookRequest{}, false
	}
	req.URL = strings.TrimSpace(req.URL)
	req.Secret = strings.TrimSpace(req.Secret)
	if req.UserID < 1 {
		writeError(w, http.StatusBadRequest, "user_id is required")
		return webhookRequest{}, false
	}
	if !validWebhookURL(req.URL) {
		writeError(w, http.StatusBadRequest, "invalid url")
		return webhookRequest{}, false
	}
	if req.Secret == "" {
		writeError(w, http.StatusBadRequest, "secret is required")
		return webhookRequest{}, false
	}
	events, msg := normalizeEvents(req.Events)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return webhookRequest{}, false
	}
	req.Events = events
	return req, true
}

func normalizeEvents(events []string) ([]string, string) {
	if len(events) == 0 {
		return nil, "events is required"
	}
	allowed := map[string]struct{}{
		UserCreated: {},
		UserUpdated: {},
		UserDeleted: {},
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(events))
	for _, event := range events {
		event = strings.TrimSpace(event)
		if _, ok := allowed[event]; !ok {
			return nil, "invalid event"
		}
		if _, ok := seen[event]; ok {
			continue
		}
		seen[event] = struct{}{}
		out = append(out, event)
	}
	slices.Sort(out)
	return out, ""
}

func validWebhookURL(raw string) bool {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

func webhooksForEvent(ctx context.Context, tx *sql.Tx, userID int64, event string) ([]webhook, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT w.id, w.user_id, w.url, w.secret, w.created_at
		FROM webhooks AS w
		JOIN webhook_events AS e ON e.webhook_id = w.id
		WHERE w.user_id = ? AND e.event = ?
		ORDER BY w.id
	`, userID, event)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hooks := []webhook{}
	for rows.Next() {
		hook, err := scanWebhook(rows)
		if err != nil {
			return nil, err
		}
		hooks = append(hooks, hook)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return hooks, nil
}

func scanWebhook(row scanner) (webhook, error) {
	var hook webhook
	err := row.Scan(&hook.ID, &hook.UserID, &hook.URL, &hook.Secret, &hook.CreatedAt)
	hook.Events = []string{}
	return hook, err
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func replaceWebhookEvents(ctx context.Context, tx *sql.Tx, webhookID int64, events []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM webhook_events WHERE webhook_id = ?`, webhookID); err != nil {
		return err
	}
	for _, event := range events {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO webhook_events (webhook_id, event) VALUES (?, ?)
		`, webhookID, event); err != nil {
			return err
		}
	}
	return nil
}

func attachEvents(ctx context.Context, db queryer, hooks []webhook) error {
	if len(hooks) == 0 {
		return nil
	}
	index := make(map[int64]int, len(hooks))
	args := make([]any, len(hooks))
	for i, hook := range hooks {
		index[hook.ID] = i
		args[i] = hook.ID
		hooks[i].Events = []string{}
	}
	rows, err := db.QueryContext(ctx, `
		SELECT webhook_id, event
		FROM webhook_events
		WHERE webhook_id IN (`+placeholders(len(hooks))+`)
		ORDER BY event
	`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var webhookID int64
		var event string
		if err := rows.Scan(&webhookID, &event); err != nil {
			return err
		}
		i, ok := index[webhookID]
		if !ok {
			continue
		}
		hooks[i].Events = append(hooks[i].Events, event)
	}
	return rows.Err()
}

func placeholders(n int) string {
	return strings.TrimRight(strings.Repeat("?,", n), ",")
}
