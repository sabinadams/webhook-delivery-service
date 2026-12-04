package api

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strings"
)

type user struct {
	ID        int64  `json:"id"`
	Email     string `json:"email"`
	CreatedAt string `json:"created_at"`
}

type userRequest struct {
	Email string `json:"email"`
}

// createUser inserts a user and records a user.created outbox event.
func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	email, ok := s.readEmail(w, r)
	if !ok {
		return
	}

	u, ok := s.changeUser(w, r, UserCreated, func(tx *sql.Tx) (user, error) {
		return scanUser(tx.QueryRowContext(r.Context(), `
			INSERT INTO users (email) VALUES (?)
			RETURNING id, email, created_at
		`, email))
	})
	if !ok {
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

// listUsers returns every user ordered by id.
func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, email, created_at FROM users ORDER BY id
	`)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	defer rows.Close()

	users := []user{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			s.writeDBError(w, err)
			return
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, users)
}

// getUser returns one user by id.
func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	row := s.db.QueryRowContext(r.Context(), `
		SELECT id, email, created_at FROM users WHERE id = ?
	`, id)
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// updateUser replaces a user's email and records a user.updated outbox event.
func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	email, ok := s.readEmail(w, r)
	if !ok {
		return
	}

	u, ok := s.changeUser(w, r, UserUpdated, func(tx *sql.Tx) (user, error) {
		return scanUser(tx.QueryRowContext(r.Context(), `
			UPDATE users SET email = ? WHERE id = ?
			RETURNING id, email, created_at
		`, email, id))
	})
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// deleteUser removes a user and records a user.deleted outbox event.
// Webhooks subscribed to that event are copied onto the payload first, because
// the foreign key deletes them in the same transaction.
func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	defer tx.Rollback()

	hooks, err := webhooksForEvent(r.Context(), tx, id, UserDeleted)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	u, err := scanUser(tx.QueryRowContext(r.Context(), `
		DELETE FROM users WHERE id = ?
		RETURNING id, email, created_at
	`, id))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	if err := insertOutbox(r.Context(), tx, UserDeleted, u, hooks); err != nil {
		log.Printf("outbox %s: %v", UserDeleted, err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if err := tx.Commit(); err != nil {
		s.writeDBError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// changeUser runs op and inserts the outbox row in one transaction.
func (s *Server) changeUser(w http.ResponseWriter, r *http.Request, eventType string, op func(*sql.Tx) (user, error)) (user, bool) {
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		s.writeDBError(w, err)
		return user{}, false
	}
	defer tx.Rollback()

	u, err := op(tx)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "user not found")
		return user{}, false
	}
	if err != nil {
		s.writeDBError(w, err)
		return user{}, false
	}
	if err := insertOutbox(r.Context(), tx, eventType, u, nil); err != nil {
		log.Printf("outbox %s: %v", eventType, err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return user{}, false
	}

	if err := tx.Commit(); err != nil {
		s.writeDBError(w, err)
		return user{}, false
	}
	return u, true
}

// readEmail decodes and validates the email in the request body.
func (s *Server) readEmail(w http.ResponseWriter, r *http.Request) (string, bool) {
	var req userRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return "", false
	}
	email := strings.TrimSpace(req.Email)
	if !validEmail(email) {
		writeError(w, http.StatusBadRequest, "invalid email")
		return "", false
	}
	return email, true
}

// validEmail requires text on both sides of @ and no spaces.
func validEmail(email string) bool {
	at := strings.Index(email, "@")
	return at > 0 && at < len(email)-1 && !strings.ContainsAny(email, " \t")
}

// scanUser reads id, email, and created_at from a query row.
func scanUser(row scanner) (user, error) {
	var u user
	err := row.Scan(&u.ID, &u.Email, &u.CreatedAt)
	return u, err
}
