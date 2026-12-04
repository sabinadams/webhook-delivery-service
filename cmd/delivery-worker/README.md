# Delivery worker

POSTs pending rows from `deliveries` to the webhook URL. The queue lives in `data/app/app.db`, the same database as the outbox. Each request body is the outbox payload, sent as `application/json`. The worker signs that body with the webhook secret and sends the hex HMAC in `X-Webhook-Signature` as `sha256=...`. `X-Webhook-Id` is the delivery id and `X-Webhook-Event` is the event name. `User-Agent` is `webhook-delivery-service`.

One poll claims at most `DELIVERY_CHUNK` due rows, then calls one URL at a time. The status of a row is saved before the next URL is called. A full chunk is polled again immediately. A short chunk waits `DELIVERY_POLL_INTERVAL`. A crash after the receiver accepted the body and before that status write leaves the row `delivering` until the claim expires, so the same `X-Webhook-Id` can be delivered again.

From the repository root, after the database migrations have run:

```bash
go run ./cmd/migrate
go run ./cmd/delivery-worker
```

`docker compose up` starts this as the `delivery-worker` service. It waits until the app has migrated the database and is serving, then polls that same file.

## Status

| Status | Meaning |
| --- | --- |
| `pending` | Waiting for `next_attempt_at`. A new row is due immediately |
| `delivering` | Claimed by a worker. A claim older than `DELIVERY_CLAIM_TIMEOUT` returns to `pending` so a crash can be retried |
| `delivered` | The endpoint returned a 2xx response |
| `dead` | Attempts are exhausted. A copy is in `delivery_dead_letters` |

A failed attempt, including network errors, timeouts, and non-2xx responses, goes back to `pending` with `last_error` set and `next_attempt_at` in the future. The delay doubles after each attempt, from `DELIVERY_BACKOFF` up to `DELIVERY_MAX_BACKOFF`. Equal jitter picks a wait between half of that delay and the full delay. The attempt that reaches `DELIVERY_MAX_ATTEMPTS` writes `delivery_dead_letters` and sets the status to `dead` in one transaction.

Redirects are not followed. A 3xx response is a failed attempt.

`DELIVERY_LOOPBACK_HOST` replaces `localhost`, `127.0.0.1`, and `::1` in the webhook URL before the call. The port and path stay. Compose sets it to `host.docker.internal`, so an address copied from the browser reaches a port published on the host. Other hosts are called as stored.

## Environment

| Variable | Default | Purpose |
| --- | --- | --- |
| `APP_DB` | `data/app/app.db` | Database holding `deliveries` and `delivery_dead_letters` |
| `DELIVERY_CHUNK` | `20` | Maximum deliveries claimed per poll |
| `DELIVERY_POLL_INTERVAL` | `1s` | Wait after a poll that was not full |
| `DELIVERY_MAX_ATTEMPTS` | `5` | Attempts before a row is dead-lettered |
| `DELIVERY_BACKOFF` | `1s` | Base delay before the next attempt |
| `DELIVERY_MAX_BACKOFF` | `1m` | Cap on the exponential delay |
| `DELIVERY_TIMEOUT` | `10s` | HTTP client timeout for one attempt |
| `DELIVERY_CLAIM_TIMEOUT` | `30s` | How long a `delivering` row can stay claimed |
| `DELIVERY_LOOPBACK_HOST` | empty | Host used in place of `localhost`, `127.0.0.1`, and `::1` |

In Compose the database path is `/data/app/app.db`.
