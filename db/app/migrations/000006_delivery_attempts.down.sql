DROP TABLE delivery_dead_letters;
DROP INDEX idx_deliveries_due;

ALTER TABLE deliveries DROP COLUMN attempts;
ALTER TABLE deliveries DROP COLUMN next_attempt_at;
ALTER TABLE deliveries DROP COLUMN claimed_at;
ALTER TABLE deliveries DROP COLUMN last_error;
ALTER TABLE deliveries DROP COLUMN delivered_at;

CREATE INDEX idx_deliveries_pending ON deliveries (id) WHERE status = 'pending';
