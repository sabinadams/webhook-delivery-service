package api

import (
	"context"
	"database/sql"

	"webhook-delivery-service/internal/sqlite"
)

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// webhooksForEvent returns the user's webhooks subscribed to event.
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

// scanWebhook reads id, user_id, url, secret, and created_at. Events start empty.
func scanWebhook(row scanner) (webhook, error) {
	var hook webhook
	err := row.Scan(&hook.ID, &hook.UserID, &hook.URL, &hook.Secret, &hook.CreatedAt)
	hook.Events = []string{}
	return hook, err
}

// replaceWebhookEvents deletes the webhook's subscriptions and inserts events.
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

// attachEvents fills Events on each webhook from webhook_events.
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
		WHERE webhook_id IN (`+sqlite.Placeholders(len(hooks))+`)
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
