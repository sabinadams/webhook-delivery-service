# A Kafka broker, later

The repository runs the [database outbox](database-outbox.md), described from the [project README](../README.md): one SQLite file, a relay that fills `deliveries`, and a worker that POSTs those rows in chunks. That matches a single consumer and a modest poll loop. This note is the broker we would add if that pattern stopped fitting.

Kafka is the next step if either of these becomes true:

- More than one independent consumer group must react to the same event.
- Polling `event_outbox` or `deliveries` is the throughput or latency limit.

The API would still commit the user change and the outbox row together. A publisher would copy unpublished rows onto a topic after that commit. Each consumer group would keep its own offset.

## When the database relay stops fitting

`published_at` is one cursor. The relay is the only reader, and it means "webhook deliveries have been queued." A second poller cannot share that column. It would skip rows the relay already marked, or it would race the relay and duplicate work. An audit log, a search projection, or a billing reaction each need their own place in the stream.

The poll loop has the other limit. The API, the relay, and the delivery worker share one SQLite file. The relay and the worker each claim a chunk, write it back, and poll again immediately when that chunk was full. Otherwise they wait for the poll interval. Latency and throughput sit behind that file. A broker replaces both loops with a partitioned log that consumers read at their own pace.

```mermaid
flowchart TD
    start[A new reaction to a user event] --> only{Is webhook delivery still the only consumer?}
    only -->|Yes| slow{Is polling the outbox or deliveries the bottleneck?}
    only -->|No| kafka[Introduce Kafka]
    slow -->|No| stay[Keep the database outbox]
    slow -->|Yes| kafka
```

## End to end

The request path does not talk to the broker. If Kafka is down, the user write still commits, and the outbox row waits for the publisher.

```mermaid
sequenceDiagram
    participant Client
    participant API
    participant DB as app.db
    participant Publisher as Outbox publisher
    participant Kafka as user.events
    participant Webhooks as Group webhook-delivery
    participant Other as Group audit

    Client->>API: Create, update, or delete a user
    API->>DB: Commit the users row and event_outbox together
    API-->>Client: HTTP response

    Publisher->>DB: Read unpublished event_outbox rows
    Publisher->>Kafka: Produce the record, keyed by user id
    Kafka-->>Publisher: Ack
    Publisher->>DB: Set published_at

    Kafka->>Webhooks: Deliver to this group's offset
    Webhooks->>Webhooks: Match subscriptions and POST the webhook
    Kafka->>Other: Deliver the same record to this group's offset
    Other->>Other: Append the audit entry
```

A crash after the broker ack and before `published_at` is set produces the record again. Consumers treat the outbox id as an idempotency key. Ordering for a single user stays intact because every event for that user uses the same partition key.

`user.deleted` still stores the subscribed webhooks on the payload. The cascade delete removes those rows in the API transaction, and a consumer that runs later cannot look them up.

## Who consumes the topic

One topic, `user.events`. The record key is the user id. Each group is a separate subscription with its own offset, so a slow audit consumer does not hold up webhook delivery, and a new group can start at the earliest retained offset or at the latest one.

```mermaid
flowchart LR
    publisher[Outbox publisher] --> topic[user.events]
    topic --> webhooks[webhook-delivery]
    topic --> audit[audit]
    topic --> more[further groups]
    webhooks --> urls[Subscribed webhook URLs]
    audit --> log[Audit store]
```

| Piece | Responsibility |
| --- | --- |
| API | Commit the business change and the outbox row. No broker call |
| Outbox publisher | The only process that sets `published_at`, and only after a broker ack |
| `user.events` | The log other groups read. Partitioned by user id |
| `webhook-delivery` | Resolve `webhook_events`, call each URL, retry inside the group |
| Any other group | Read the same records for a different job |

The `deliveries` table would stop being the work queue. The webhook group would call the URLs from the Kafka record. A row in `deliveries` could remain as the attempt history, written by that group, rather than a table another process polls.

## What stays the same

The outbox remains the source of the event. Kafka is a copy made after commit, which is what makes several consumer groups and a faster handoff possible without giving up the guarantee that a user change and its event succeed or fail together.
