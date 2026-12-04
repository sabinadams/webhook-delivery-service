# Database outbox

User changes, the event log, and the webhook queue all live in one SQLite file, `data/app/app.db`. The API writes an outbox row in the same transaction as the user change. A relay polls that table and turns each event into one `deliveries` row per subscribed webhook.

That is the whole integration path. Webhook delivery is the only reaction to a user event, so one database cursor is enough, and the platform does not have to run a broker for it. [Kafka](README.md) is the shape we would add if that stopped being true.

Compose can still start NATS. Nothing in this flow publishes to it.

## End to end

```mermaid
sequenceDiagram
    participant Client
    participant API
    participant DB as app.db
    participant Relay as Outbox relay

    Client->>API: Create, update, or delete a user
    API->>DB: Begin transaction
    API->>DB: Write the users row
    API->>DB: Insert event_outbox
    API->>DB: Commit
    API-->>Client: HTTP response

    loop Until the unpublished chunk is short
        Relay->>DB: Select unpublished event_outbox rows
        Relay->>DB: Load webhooks subscribed to those events
        Relay->>DB: Begin transaction
        Relay->>DB: Insert one deliveries row per webhook
        Relay->>DB: Set published_at on the outbox rows
        Relay->>DB: Commit
    end
```

A full chunk is polled again immediately. A short chunk waits `OUTBOX_POLL_INTERVAL` (default 1 second). `OUTBOX_CHUNK` defaults to 100.

`deliveries.status` starts at `pending`. The HTTP call to the webhook URL is a later worker. This service stops once the row is queued.

## Tables

| Table            | Role                                                                                 |
| ---------------- | ------------------------------------------------------------------------------------ |
| `users`          | The account the API just changed                                                     |
| `webhooks`       | A URL and secret registered to a user                                                |
| `webhook_events` | The event names that webhook accepts: `user.created`, `user.updated`, `user.deleted` |
| `event_outbox`   | Durable event log. `published_at` is null until the relay has queued deliveries      |
| `deliveries`     | One pending call per outbox row and webhook. Unique on `(outbox_id, webhook_id)`     |

## The API writes the event with the change

Create and update commit the `users` write and the `event_outbox` insert together. If either fails, neither stays. The request does not publish anywhere else.

```mermaid
flowchart LR
    request[User request] --> tx[One transaction]
    tx --> users[(users)]
    tx --> outbox[(event_outbox)]
```

Delete is the same transaction, with one extra read. `webhooks.user_id` is `ON DELETE CASCADE`, so the delete removes the user's webhooks before the relay can see them. The handler loads webhooks subscribed to `user.deleted` first and stores that list on the outbox payload.

```mermaid
sequenceDiagram
    participant API
    participant DB as app.db

    API->>DB: Begin transaction
    API->>DB: Select webhooks subscribed to user.deleted
    API->>DB: Delete the user
    Note over DB: Cascade removes that user's webhooks
    API->>DB: Insert event_outbox with the webhook snapshot
    API->>DB: Commit
```

## The relay fans one event out to subscriptions

For `user.created` and `user.updated`, the relay loads webhooks for the users in the chunk and keeps a webhook only when `webhook_events` contains that event. For `user.deleted`, it uses the snapshot on the payload.

Delivery inserts and the `published_at` update commit in one transaction. A crash before that commit leaves the outbox row unpublished and writes no delivery. A replay that does insert again hits `ON CONFLICT (outbox_id, webhook_id) DO NOTHING`.

```mermaid
flowchart TD
    chunk[Unpublished outbox chunk] --> kind{Event}
    kind -->|user.created or user.updated| query[Join webhooks to webhook_events]
    kind -->|user.deleted| snapshot[Use webhooks stored on the payload]
    query --> write[Insert deliveries and set published_at]
    snapshot --> write
    write --> queue[(deliveries pending)]
```

## Why a database is enough here

Webhook delivery is the only consumer of these events. `published_at` is that consumer's cursor: once the relay has queued the matching webhooks, no other process needs the same row.

The durability that a broker would provide is already in the transaction. The user change and the event commit together, and the queue write and the cursor move commit together. Retry is a poll of rows whose `published_at` is still null.

The operating surface is the app database file. There is no topic, partition, or consumer-offset store on this path.
