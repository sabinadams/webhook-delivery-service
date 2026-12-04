# App API

JSON API for users and the webhooks registered to them. The database is `data/app/app.db`.

From the repository root:

```bash
go run ./cmd/migrate
go run ./cmd/app
```

The server listens on `:8080`. `ADDR` changes the listen address, and `APP_DB` changes the database path.

Requests and responses use `application/json`. Unknown JSON fields are rejected. Successful deletes return `204` with an empty body. Other errors return:

```json
{"error":"user not found"}
```

`created_at` is UTC in `YYYY-MM-DD HH:MM:SS`. Deleting a user deletes that user's webhooks.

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
  "created_at": "2026-12-04 19:18:49"
}
```

`url` must be an absolute `http` or `https` URL. `secret` is required. `user_id` must refer to an existing user.

### `POST /webhooks`

```json
{"user_id":1,"url":"https://example.com/hooks/orders","secret":"topsecret"}
```

`201` returns the webhook. `400` `invalid json`, `user_id is required`, `invalid url`, `secret is required`, or `user not found`.

### `GET /webhooks`

`200` returns a JSON array of webhooks, ordered by `id`.

### `GET /webhooks/{id}`

`200` returns the webhook. `400` `invalid id`. `404` `webhook not found`.

### `PUT /webhooks/{id}`

Replaces `user_id`, `url`, and `secret`. The body matches create. `200` returns the webhook. `created_at` does not change. `400` for the same validation errors as create, plus `invalid id`. `404` `webhook not found`.

### `DELETE /webhooks/{id}`

`204` on success. `400` `invalid id`. `404` `webhook not found`.
