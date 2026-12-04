package api

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

type webhook struct {
	ID        int64  `json:"id"`
	UserID    int64  `json:"user_id"`
	URL       string `json:"url"`
	Secret    string `json:"secret"`
	CreatedAt string `json:"created_at"`
}

type webhookRequest struct {
	UserID int64  `json:"user_id"`
	URL    string `json:"url"`
	Secret string `json:"secret"`
}

func (s *Server) createWebhook(w http.ResponseWriter, r *http.Request) {
	req, ok := s.readWebhook(w, r)
	if !ok {
		return
	}

	row := s.db.QueryRowContext(r.Context(), `
		INSERT INTO webhooks (user_id, url, secret) VALUES (?, ?, ?)
		RETURNING id, user_id, url, secret, created_at
	`, req.UserID, req.URL, req.Secret)
	hook, err := scanWebhook(row)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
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
	writeJSON(w, http.StatusOK, hook)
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

	row := s.db.QueryRowContext(r.Context(), `
		UPDATE webhooks SET user_id = ?, url = ?, secret = ? WHERE id = ?
		RETURNING id, user_id, url, secret, created_at
	`, req.UserID, req.URL, req.Secret, id)
	hook, err := scanWebhook(row)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "webhook not found")
		return
	}
	if err != nil {
		s.writeDBError(w, err)
		return
	}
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
	return req, true
}

func validWebhookURL(raw string) bool {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

func scanWebhook(row scanner) (webhook, error) {
	var hook webhook
	err := row.Scan(&hook.ID, &hook.UserID, &hook.URL, &hook.Secret, &hook.CreatedAt)
	return hook, err
}
