# App API

JSON API for users and the webhooks registered to them. The database is `data/app/app.db`.

From the repository root:

```bash
go run ./cmd/migrate
go run ./cmd/app
```

The server listens on `:8080`. `ADDR` changes the listen address, and `APP_DB` changes the database path. `docker compose up` starts this API on port 8080 after migrating `data/app/app.db`.

Requests and responses use `application/json`. Unknown JSON fields are rejected. Successful deletes return `204` with an empty body. Other errors return:

```json
{"error":"user not found"}
```

`created_at` is UTC in `YYYY-MM-DD HH:MM:SS`. Deleting a user deletes that user's webhooks.

Creating, updating, or deleting a user also inserts an `event_outbox` row in the same transaction. A delete copies the webhooks subscribed to `user.deleted` onto that event before the webhooks are removed. The [database outbox](../../docs/database-outbox.md) describes how those rows become webhook calls.

## Health

### `GET /healthz`

```json
{"status":"ok"}
```

## Users

A user is:

```json
{"id":1,"email":"ada@example.com","created_at":"2026-12-04 19:18:48"}
```

`email` must contain `@`, with text on both sides and no spaces.

### `POST /users`

```json
{"email":"ada@example.com"}
```

`201` returns the user. `400` `invalid json` or `invalid email`. `409` `email already exists`.

### `GET /users`

`200` returns a JSON array of users, ordered by `id`. The array is empty when there are no users.

### `GET /users/{id}`

`200` returns the user. `400` `invalid id`. `404` `user not found`.

### `PUT /users/{id}`

Replaces the email. The body matches create. `200` returns the user. `created_at` does not change. `400` `invalid id`, `invalid json`, or `invalid email`. `404` `user not found`. `409` `email already exists`.

### `DELETE /users/{id}`

`204` on success. `400` `invalid id`. `404` `user not found`. Webhooks for this user are deleted with the user.

## Webhooks

A webhook is:

```json
{
  "id": 1,
  "user_id": 1,
  "url": "https://example.com/hooks/orders",
  "secret": "topsecret",
  "events": ["user.created", "user.updated"],
  "created_at": "2026-12-04 19:18:49"
}
```

`url` must be an absolute `http` or `https` URL. `secret` is required. `user_id` must refer to an existing user. `events` lists the event names this webhook receives: `user.created`, `user.updated`, and `user.deleted`. At least one is required. Duplicate names are stored once, in sorted order. The delivery worker signs request bodies with `secret`.

### `POST /webhooks`

```json
{"user_id":1,"url":"https://example.com/hooks/orders","secret":"topsecret","events":["user.created","user.updated"]}
```

`201` returns the webhook. `400` `invalid json`, `user_id is required`, `invalid url`, `secret is required`, `events is required`, `invalid event`, or `user not found`.

### `GET /webhooks`

`200` returns a JSON array of webhooks, ordered by `id`.

### `GET /webhooks/{id}`

`200` returns the webhook. `400` `invalid id`. `404` `webhook not found`.

### `PUT /webhooks/{id}`

Replaces `user_id`, `url`, `secret`, and `events`. The body matches create. `200` returns the webhook. `created_at` does not change. `400` for the same validation errors as create, plus `invalid id`. `404` `webhook not found`.

### `DELETE /webhooks/{id}`

`204` on success. `400` `invalid id`. `404` `webhook not found`.
