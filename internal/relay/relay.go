package relay

import (
	"context"
	"database/sql"
	"fmt"
)

// Poll reads one chunk of unpublished outbox rows, loads the webhooks for the
// users in that chunk, and registers a pending delivery for each webhook.
// The delivery rows and the published_at marks commit in one transaction.
// User deletions carry their webhooks on the event, because the user delete
// removes those rows before the relay runs.
func Poll(ctx context.Context, db *sql.DB, chunk int) (int, error) {
	if chunk < 1 {
		return 0, fmt.Errorf("chunk size must be positive")
	}

	events, err := unpublished(ctx, db, chunk)
	if err != nil || len(events) == 0 {
		return 0, err
	}

	hooks, err := webhooksForUsers(ctx, db, userIDs(events), subjects(events))
	if err != nil {
		return 0, err
	}

	if err := publish(ctx, db, events, hooks); err != nil {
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

// userIDs returns the distinct user ids that still have webhook rows to look up.
// Deleted users are skipped because their webhooks are already on the event.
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

// subjects returns the distinct event names to match against webhook_events.
// user.deleted is skipped because those deliveries use the payload snapshot.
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
