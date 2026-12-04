package api

import (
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

// createWebhook inserts a webhook and its event subscriptions.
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

// listWebhooks returns every webhook with its subscribed events.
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

// getWebhook returns one webhook and its subscribed events.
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

// updateWebhook replaces a webhook's user, URL, secret, and event subscriptions.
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

// deleteWebhook removes a webhook. Its event rows cascade with it.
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

// readWebhook decodes the body and checks the user, URL, secret, and events.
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

// normalizeEvents keeps known event names, drops duplicates, and sorts them.
// The second result is an error message, or empty when the list is usable.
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

// validWebhookURL reports whether raw is an absolute http or https URL.
func validWebhookURL(raw string) bool {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}
