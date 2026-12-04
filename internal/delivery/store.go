package delivery

import (
	"context"
	"database/sql"
	"time"
)

const sqliteTimeLayout = "2006-01-02 15:04:05.000"

// reclaim returns delivering rows whose claim is older than staleBefore to pending.
func reclaim(ctx context.Context, db *sql.DB, staleBefore time.Time) error {
	_, err := db.ExecContext(ctx, `
		UPDATE deliveries
		SET status = 'pending', claimed_at = NULL
		WHERE status = 'delivering'
		  AND (claimed_at IS NULL OR claimed_at <= ?)
	`, sqliteTime(staleBefore))
	return err
}

// claim marks a chunk of due pending rows as delivering and increments attempts.
func claim(ctx context.Context, db *sql.DB, cfg Config) ([]job, error) {
	now := sqliteTime(cfg.Now())
	rows, err := db.QueryContext(ctx, `
		UPDATE deliveries
		SET status = 'delivering',
		    attempts = attempts + 1,
		    claimed_at = ?,
		    last_error = NULL
		WHERE id IN (
			SELECT id FROM deliveries
			WHERE status = 'pending'
			  AND (next_attempt_at IS NULL OR next_attempt_at <= ?)
			ORDER BY next_attempt_at, id
			LIMIT ?
		)
		RETURNING id, outbox_id, webhook_id, user_id, url, secret, subject, payload, attempts
	`, now, now, cfg.Chunk)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var jobs []job
	for rows.Next() {
		var job job
		if err := rows.Scan(&job.ID, &job.OutboxID, &job.WebhookID, &job.UserID, &job.URL, &job.Secret, &job.Subject, &job.Payload, &job.Attempts); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

// markDelivered records a successful call and clears the claim.
func markDelivered(ctx context.Context, db *sql.DB, id int64, now time.Time) error {
	_, err := db.ExecContext(ctx, `
		UPDATE deliveries
		SET status = 'delivered',
		    delivered_at = ?,
		    claimed_at = NULL,
		    next_attempt_at = NULL,
		    last_error = NULL
		WHERE id = ? AND status = 'delivering'
	`, sqliteTime(now), id)
	return err
}

// scheduleRetry returns a delivery to pending at next and stores lastError.
func scheduleRetry(ctx context.Context, db *sql.DB, id int64, next time.Time, lastError string) error {
	_, err := db.ExecContext(ctx, `
		UPDATE deliveries
		SET status = 'pending',
		    claimed_at = NULL,
		    next_attempt_at = ?,
		    last_error = ?
		WHERE id = ? AND status = 'delivering'
	`, sqliteTime(next), lastError, id)
	return err
}

// deadLetter copies the delivery into delivery_dead_letters and marks it dead.
func deadLetter(ctx context.Context, db *sql.DB, job job, lastError string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO delivery_dead_letters (
			delivery_id, outbox_id, webhook_id, user_id, url, subject, payload, attempts, last_error
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (delivery_id) DO NOTHING
	`, job.ID, job.OutboxID, job.WebhookID, job.UserID, job.URL, job.Subject, job.Payload, job.Attempts, lastError); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE deliveries
		SET status = 'dead',
		    claimed_at = NULL,
		    next_attempt_at = NULL,
		    last_error = ?
		WHERE id = ? AND status = 'delivering'
	`, lastError, job.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// release returns an in-flight delivery to pending after the worker is canceled.
// The update uses a context that survives cancellation so the claim is not left behind.
func release(ctx context.Context, db *sql.DB, id int64, lastError string) error {
	_, err := db.ExecContext(context.WithoutCancel(ctx), `
		UPDATE deliveries
		SET status = 'pending', claimed_at = NULL, last_error = ?
		WHERE id = ? AND status = 'delivering'
	`, lastError, id)
	return err
}

// sqliteTime formats t as a UTC timestamp that sorts lexicographically.
func sqliteTime(t time.Time) string {
	return t.UTC().Format(sqliteTimeLayout)
}
