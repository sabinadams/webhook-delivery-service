package relay

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"webhook-delivery-service/internal/sqlite"
)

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

// unpublished loads the oldest outbox rows that have not been published.
// Each payload supplies the user id and, for deletes, the webhook snapshot.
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

// webhooksForUsers returns webhooks grouped by user id and event name.
// A webhook is included only when webhook_events contains that event.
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
		WHERE w.user_id IN (`+sqlite.Placeholders(len(userIDs))+`)
		  AND e.event IN (`+sqlite.Placeholders(len(subjects))+`)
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
