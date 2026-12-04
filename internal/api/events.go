package api

import (
	"context"
	"database/sql"
	"encoding/json"
)

const (
	UserCreated = "user.created"
	UserUpdated = "user.updated"
	UserDeleted = "user.deleted"
)

type userEvent struct {
	Type string `json:"type"`
	Data user   `json:"data"`
}

func insertOutbox(ctx context.Context, tx *sql.Tx, eventType string, u user) error {
	body, err := json.Marshal(userEvent{Type: eventType, Data: u})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO event_outbox (subject, payload) VALUES (?, ?)
	`, eventType, string(body))
	return err
}
