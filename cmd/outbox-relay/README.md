# Outbox relay

Moves unpublished rows from `event_outbox` in the app database into the delivery queue. It does not call webhook URLs. Each matching webhook becomes one `pending` row in `data/delivery/delivery.db`.

From the repository root, after the app database exists and the delivery migrations have run:

```bash
go run ./cmd/migrate up delivery
go run ./cmd/outbox-relay
```

`docker compose up` starts this as the `outbox-relay` service. That service migrates the delivery database, then runs the relay. It shares `./data/app` and `./data/delivery` with the database services.

## What one poll does

1. Read up to `OUTBOX_CHUNK` rows from `event_outbox` where `published_at` is null, oldest first.
2. Load the webhooks for the users in that chunk. The query keeps a webhook only when `webhook_events` contains the event subject (`user.created` or `user.updated`).
3. Insert one `deliveries` row per event and webhook. `UNIQUE (outbox_id, webhook_id)` with `ON CONFLICT DO NOTHING` makes a repeated poll safe.
4. Set `published_at` on those outbox rows.

A full chunk is polled again immediately. A short chunk waits `OUTBOX_POLL_INTERVAL`.

`user.deleted` is different. Deleting a user removes that user's webhooks in the same transaction, so the relay cannot look them up later. The app stores the webhooks subscribed to `user.deleted` on the outbox payload, and the relay registers deliveries from that snapshot.

## Environment

| Variable | Default | Purpose |
| --- | --- | --- |
| `APP_DB` | `data/app/app.db` | App database, including `event_outbox` |
| `DELIVERY_DB` | `data/delivery/delivery.db` | Delivery queue |
| `OUTBOX_CHUNK` | `100` | Maximum outbox rows per poll |
| `OUTBOX_POLL_INTERVAL` | `1s` | Wait after a poll that was not full |

In Compose those paths are `/data/app/app.db` and `/data/delivery/delivery.db`.
