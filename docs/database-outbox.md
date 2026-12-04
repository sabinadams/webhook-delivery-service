# Database outbox

User changes, the event log, and the webhook queue all live in one SQLite file, `data/app/app.db`. The API writes an outbox row in the same transaction as the user change. A relay polls that table and turns each event into one `deliveries` row per subscribed webhook. A worker then POSTs those rows and records the result.

Webhook delivery is the only reaction to a user event, so one database is enough, and the platform does not have to run a broker for it. [Kafka](README.md) is the shape we would add if that stopped being true.

Compose can still start NATS. Nothing in this flow publishes to it.

## End to end

```mermaid
sequenceDiagram
    participant Client
    participant API
    participant DB as app.db
    participant Relay as Outbox relay
    participant Worker as Delivery worker
    participant URL as Webhook URL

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

    loop Until the due chunk is short
        Worker->>DB: Claim due pending rows as delivering
        Worker->>URL: POST the signed payload
        alt 2xx
            Worker->>DB: Status delivered
        else attempts remain
            Worker->>DB: Status pending with a jittered next_attempt_at
        else attempts exhausted
            Worker->>DB: Status dead and a delivery_dead_letters row
        end
    end
```

A full chunk is polled again immediately. A short chunk waits for the poll interval. The relay uses `OUTBOX_CHUNK` (default 100) and `OUTBOX_POLL_INTERVAL` (default 1 second). The worker uses `DELIVERY_CHUNK` (default 20) and `DELIVERY_POLL_INTERVAL` (default 1 second). Inside a delivery chunk the worker calls one URL at a time and saves that row before calling the next.

## Tables

| Table            | Role                                                                                 |
| ---------------- | ------------------------------------------------------------------------------------ |
| `users`          | The account the API just changed                                                     |
| `webhooks`       | A URL and secret registered to a user                                                |
| `webhook_events` | The event names that webhook accepts: `user.created`, `user.updated`, `user.deleted` |
| `event_outbox`   | Durable event log. `published_at` is null until the relay has queued deliveries      |
| `deliveries`     | One call per outbox row and webhook. Status is `pending`, `delivering`, `delivered`, or `dead`. Unique on `(outbox_id, webhook_id)` |
| `delivery_dead_letters` | Attempts that ran out. One row per dead delivery |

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

## The worker calls the webhook

The worker claims up to `DELIVERY_CHUNK` due `pending` rows, setting each to `delivering` and incrementing `attempts`. It then POSTs one payload at a time. The body is the outbox JSON, signed with HMAC-SHA256 of that body. The request carries `X-Webhook-Signature: sha256=...`, `X-Webhook-Id`, and `X-Webhook-Event`. A 2xx response sets the status to `delivered` before the next URL is called. Redirects are not followed. Each call times out after `DELIVERY_TIMEOUT` (default 10 seconds).

Any other result stays retryable until `DELIVERY_MAX_ATTEMPTS` (default 5). The next wait doubles from `DELIVERY_BACKOFF` (default 1 second) and is capped at `DELIVERY_MAX_BACKOFF` (default 1 minute). Equal jitter chooses a time between half of that delay and the full delay, stored on `next_attempt_at`. The attempt that reaches the limit inserts `delivery_dead_letters` and sets the status to `dead` in one transaction.

A row left in `delivering` past `DELIVERY_CLAIM_TIMEOUT` (default 30 seconds) returns to `pending`, so a crash during the HTTP call is retried. The same delivery id can therefore be posted more than once.

```mermaid
flowchart TD
    due[Due pending rows] --> claim[Claim a chunk as delivering]
    claim --> post[POST one signed payload, then save its status]
    post -->|2xx| ok[Status delivered]
    post -->|failure and attempts remain| retry[Status pending with jittered next_attempt_at]
    post -->|attempts exhausted| dead[Status dead and a dead-letter row]
```

## Why a database is enough here

Webhook delivery is the only consumer of these events. `published_at` is that consumer's cursor: once the relay has queued the matching webhooks, no other process needs the same row.

The durability that a broker would provide is already in the transaction. The user change and the event commit together, and the queue write and the cursor move commit together. An outbox row is retried by polling where `published_at` is still null. A webhook call is retried from its own `deliveries` row through `attempts` and `next_attempt_at`.

The operating surface is the app database file. There is no topic, partition, or consumer-offset store on this path.
