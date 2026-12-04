# Outbox relay

Moves unpublished rows from `event_outbox` into the `deliveries` queue. Both tables live in `data/app/app.db`. The relay does not call webhook URLs. Each matching webhook becomes one `pending` row. The [delivery worker](../delivery-worker/README.md) calls those URLs in its own chunks of `DELIVERY_CHUNK`.

From the repository root, after the database migrations have run:

```bash
go run ./cmd/migrate
go run ./cmd/outbox-relay
```

`docker compose up` starts this as the `outbox-relay` service. It waits until the app has migrated the database and is serving, then polls that same file.

## What one poll does

1. Read up to `OUTBOX_CHUNK` rows from `event_outbox` where `published_at` is null, oldest first.
2. Load the webhooks for the users in that chunk. The query keeps a webhook only when `webhook_events` contains the event subject (`user.created` or `user.updated`).
3. In one transaction, insert one `deliveries` row per event and webhook, then set `published_at` on those outbox rows. `UNIQUE (outbox_id, webhook_id)` with `ON CONFLICT DO NOTHING` makes a repeated insert safe.

A full chunk is polled again immediately. A short chunk waits `OUTBOX_POLL_INTERVAL`.

`user.deleted` is different. Deleting a user removes that user's webhooks in the same transaction, so the relay cannot look them up later. The app stores the webhooks subscribed to `user.deleted` on the outbox payload, and the relay registers deliveries from that snapshot.

## Environment

| Variable | Default | Purpose |
| --- | --- | --- |
| `APP_DB` | `data/app/app.db` | Database holding `event_outbox` and `deliveries` |
| `OUTBOX_CHUNK` | `100` | Maximum outbox rows per poll |
| `OUTBOX_POLL_INTERVAL` | `1s` | Wait after a poll that was not full |

In Compose the database path is `/data/app/app.db`.
