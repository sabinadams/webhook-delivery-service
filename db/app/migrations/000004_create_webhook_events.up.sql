CREATE TABLE webhook_events (
    webhook_id INTEGER NOT NULL REFERENCES webhooks (id) ON DELETE CASCADE,
    event TEXT NOT NULL,
    PRIMARY KEY (webhook_id, event)
);

INSERT INTO webhook_events (webhook_id, event)
SELECT webhooks.id, events.event
FROM webhooks
CROSS JOIN (
    SELECT 'user.created' AS event
    UNION ALL SELECT 'user.updated'
    UNION ALL SELECT 'user.deleted'
) AS events;
