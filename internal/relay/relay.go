package relay

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// Poll reads one chunk of unpublished outbox rows, loads the webhooks for the
// users in that chunk, and registers a pending delivery for each webhook.
// User deletions carry their webhooks on the event, because the user delete
// removes those rows before the relay runs.
func Poll(ctx context.Context, app, delivery *sql.DB, chunk int) (int, error) {
	if chunk < 1 {
		return 0, fmt.Errorf("chunk size must be positive")
	}

	events, err := unpublished(ctx, app, chunk)
	if err != nil || len(events) == 0 {
		return 0, err
	}

	hooks, err := webhooksForUsers(ctx, app, userIDs(events), subjects(events))
	if err != nil {
		return 0, err
	}

	if err := register(ctx, delivery, events, hooks); err != nil {
		return 0, err
	}
	if err := markPublished(ctx, app, events); err != nil {
		return 0, err
	}
	return len(events), nil
}

type outboxEvent struct {
	ID       int64
	Subject  string
	Payload  string
	UserID   int64
	Webhooks []webhook
}

type webhook struct {
	ID     int64
	UserID int64
	URL    string
	Secret string
}

type eventPayload struct {
	Data struct {
		ID int64 `json:"id"`
	} `json:"data"`
	Webhooks []struct {
		ID     int64  `json:"id"`
		UserID int64  `json:"user_id"`
		URL    string `json:"url"`
		Secret string `json:"secret"`
	} `json:"webhooks"`
}

func unpublished(ctx context.Context, app *sql.DB, chunk int) ([]outboxEvent, error) {
	rows, err := app.QueryContext(ctx, `
		SELECT id, subject, payload
		FROM event_outbox
		WHERE published_at IS NULL
		ORDER BY id
		LIMIT ?
	`, chunk)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var events []outboxEvent
	for rows.Next() {
		var event outboxEvent
		if err := rows.Scan(&event.ID, &event.Subject, &event.Payload); err != nil {
			return nil, err
		}
		var payload eventPayload
		if err := json.Unmarshal([]byte(event.Payload), &payload); err != nil {
			return nil, fmt.Errorf("outbox %d: %w", event.ID, err)
		}
		event.UserID = payload.Data.ID
		for _, hook := range payload.Webhooks {
			event.Webhooks = append(event.Webhooks, webhook{
				ID: hook.ID, UserID: hook.UserID, URL: hook.URL, Secret: hook.Secret,
			})
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func userIDs(events []outboxEvent) []int64 {
	seen := map[int64]struct{}{}
	var ids []int64
	for _, event := range events {
		if event.Subject == "user.deleted" || event.UserID == 0 {
			continue
		}
		if _, ok := seen[event.UserID]; ok {
			continue
		}
		seen[event.UserID] = struct{}{}
		ids = append(ids, event.UserID)
	}
	return ids
}

func subjects(events []outboxEvent) []string {
	seen := map[string]struct{}{}
	var names []string
	for _, event := range events {
		if event.Subject == "user.deleted" || event.Subject == "" {
			continue
		}
		if _, ok := seen[event.Subject]; ok {
			continue
		}
		seen[event.Subject] = struct{}{}
		names = append(names, event.Subject)
	}
	return names
}

func webhooksForUsers(ctx context.Context, app *sql.DB, userIDs []int64, subjects []string) (map[int64]map[string][]webhook, error) {
	hooks := map[int64]map[string][]webhook{}
	if len(userIDs) == 0 || len(subjects) == 0 {
		return hooks, nil
	}

	args := make([]any, 0, len(userIDs)+len(subjects))
	for _, id := range userIDs {
		args = append(args, id)
	}
	for _, subject := range subjects {
		args = append(args, subject)
	}
	rows, err := app.QueryContext(ctx, `
		SELECT w.id, w.user_id, w.url, w.secret, e.event
		FROM webhooks AS w
		JOIN webhook_events AS e ON e.webhook_id = w.id
		WHERE w.user_id IN (`+placeholders(len(userIDs))+`)
		  AND e.event IN (`+placeholders(len(subjects))+`)
		ORDER BY w.id
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var hook webhook
		var event string
		if err := rows.Scan(&hook.ID, &hook.UserID, &hook.URL, &hook.Secret, &event); err != nil {
			return nil, err
		}
		if hooks[hook.UserID] == nil {
			hooks[hook.UserID] = map[string][]webhook{}
		}
		hooks[hook.UserID][event] = append(hooks[hook.UserID][event], hook)
	}
	return hooks, rows.Err()
}

func register(ctx context.Context, delivery *sql.DB, events []outboxEvent, byUser map[int64]map[string][]webhook) error {
	tx, err := delivery.BeginTx(ctx, nil)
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
	return tx.Commit()
}

func markPublished(ctx context.Context, app *sql.DB, events []outboxEvent) error {
	args := make([]any, len(events))
	for i, event := range events {
		args[i] = event.ID
	}
	_, err := app.ExecContext(ctx, `
		UPDATE event_outbox
		SET published_at = CURRENT_TIMESTAMP
		WHERE published_at IS NULL
		  AND id IN (`+placeholders(len(events))+`)
	`, args...)
	return err
}

func placeholders(n int) string {
	return strings.TrimRight(strings.Repeat("?,", n), ",")
}
