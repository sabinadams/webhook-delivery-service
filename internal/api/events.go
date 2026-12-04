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
	Type     string    `json:"type"`
	Data     user      `json:"data"`
	Webhooks []webhook `json:"webhooks,omitempty"`
}

// insertOutbox stores a user event on the current transaction.
// hooks is included for user.deleted so the relay can enqueue deliveries
// after those webhook rows are gone.
func insertOutbox(ctx context.Context, tx *sql.Tx, eventType string, u user, hooks []webhook) error {
	body, err := json.Marshal(userEvent{Type: eventType, Data: u, Webhooks: hooks})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO event_outbox (subject, payload) VALUES (?, ?)
	`, eventType, string(body))
	return err
}
