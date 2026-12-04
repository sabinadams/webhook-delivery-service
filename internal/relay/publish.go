package relay

import (
	"context"
	"database/sql"

	"webhook-delivery-service/internal/sqlite"
)

// publish inserts one pending delivery per subscribed webhook and marks the
// outbox rows published, in a single transaction.
func publish(ctx context.Context, db *sql.DB, events []outboxEvent, byUser map[int64]map[string][]webhook) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, event := range events {
		var hooks []webhook
		if event.Subject == "user.deleted" {
			hooks = event.Webhooks
		} else if subscribed := byUser[event.UserID]; subscribed != nil {
			hooks = subscribed[event.Subject]
		}
		for _, hook := range hooks {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO deliveries (outbox_id, webhook_id, user_id, url, secret, subject, payload)
				VALUES (?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (outbox_id, webhook_id) DO NOTHING
			`, event.ID, hook.ID, hook.UserID, hook.URL, hook.Secret, event.Subject, event.Payload); err != nil {
				return err
			}
		}
	}

	args := make([]any, len(events))
	for i, event := range events {
		args[i] = event.ID
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE event_outbox
		SET published_at = CURRENT_TIMESTAMP
		WHERE published_at IS NULL
		  AND id IN (`+sqlite.Placeholders(len(events))+`)
	`, args...); err != nil {
		return err
	}
	return tx.Commit()
}
