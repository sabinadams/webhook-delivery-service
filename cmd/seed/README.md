# Seed

Inserts three users and one webhook each into `data/app/app.db`. It does not write `event_outbox` or `deliveries`.

From the repository root, after migrations have run:

```bash
go run ./cmd/seed
go run ./cmd/seed -reset
```

`-reset` deletes those three users first. Their webhooks go with them. Other users stay.

Each webhook URL is under `WEBHOOK_SINK_URL`. When that variable is empty, the URLs point at the Webhook Tester service in Compose:

`http://webhook-tester:8080/11111111-2222-3333-4444-555555555555/<name>`

Open <http://127.0.0.1:5173> to change a user and fire an event. Captured requests show up at <http://127.0.0.1:8089/s/11111111-2222-3333-4444-555555555555>.
