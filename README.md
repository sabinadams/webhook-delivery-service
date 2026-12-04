# Webhook delivery

A user change becomes an HTTP call to the webhooks subscribed to that event. The event is written in the same database transaction as the change, then two pollers turn it into a signed POST.

Everything for that path lives in one SQLite file, `data/app/app.db`: the users, their webhooks, the outbox, and the delivery queue. [The database outbox](docs/database-outbox.md) is the full description of this pattern, including the chunk sizes, retries, and the delete snapshot.

## How a change becomes a call

The API commits the `users` row and an `event_outbox` row together. The relay polls unpublished outbox rows, matches each event to the webhooks subscribed to it, and inserts one `deliveries` row per match. That insert and the `published_at` update commit together. The worker then claims due deliveries and POSTs the outbox payload, one URL at a time, recording the status before the next call.

```mermaid
flowchart LR
    api[API] -->|same transaction| db[(app.db)]
    db --> relay[Outbox relay]
    relay -->|deliveries| db
    db --> worker[Delivery worker]
    worker --> url[Webhook URL]
```

Events are `user.created`, `user.updated`, and `user.deleted`. A webhook listens to the subset stored in `webhook_events`. A delete stores the subscribed webhooks on the outbox payload before they cascade away, and the relay uses that snapshot for `user.deleted`.

A 2xx response marks the delivery `delivered`. Anything else is retried with jitter until the attempt limit, then written to `delivery_dead_letters` with status `dead`. The body is signed with HMAC-SHA256 in `X-Webhook-Signature`.

## Processes

| Process | What it does |
| --- | --- |
| [API](cmd/app/README.md) | User and webhook CRUD. Writes the outbox row in the user transaction |
| [Outbox relay](cmd/outbox-relay/README.md) | Polls `event_outbox` and queues one delivery per subscribed webhook |
| [Delivery worker](cmd/delivery-worker/README.md) | POSTs those rows, retries, and dead-letters |
| [Desk](web/) | UI for users, webhooks, and the delivery bodies |

`docker compose up` builds these, migrates `data/app/app.db`, and serves them.

| | |
| --- | --- |
| API | <http://127.0.0.1:8080> |
| Desk | <http://127.0.0.1:5173> |
| Webhook Tester | <http://127.0.0.1:8089> |

`go run ./cmd/seed` inserts three users and their webhooks. It writes those tables only. **New webhook URL** on the desk creates a Webhook Tester session and copies the capture address.

## If this pattern stops fitting

A second consumer of the same event, or a poll loop that cannot keep up, is the point where a broker earns its place. That option is written up separately in [A Kafka broker, later](docs/README.md).
