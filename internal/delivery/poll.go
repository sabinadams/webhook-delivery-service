package delivery

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"net/http"
	"time"
)

// Config controls one delivery poll. Now and Rand default to the wall clock
// and a new random source when unset.
type Config struct {
	Chunk        int
	MaxAttempts  int
	BaseBackoff  time.Duration
	MaxBackoff   time.Duration
	ClaimTimeout time.Duration
	// LoopbackHost replaces localhost, 127.0.0.1, and ::1 when calling a webhook.
	// Empty leaves those URLs unchanged.
	LoopbackHost string
	Now          func() time.Time
	Rand         *rand.Rand
}

// Result counts the deliveries a poll finished classifying.
type Result struct {
	Delivered int
	Retried   int
	Dead      []int64
}

type job struct {
	ID        int64
	OutboxID  int64
	WebhookID int64
	UserID    int64
	URL       string
	Secret    string
	Subject   string
	Payload   string
	Attempts  int
}

// Poll claims a chunk of due deliveries, POSTs each payload, and records the
// outcome. A 2xx response marks the row delivered. Any other failure schedules
// another attempt with equal jitter until MaxAttempts, then writes a
// delivery_dead_letters row and marks the delivery dead.
func Poll(ctx context.Context, db *sql.DB, client *http.Client, cfg Config) (Result, error) {
	if client == nil {
		return Result{}, fmt.Errorf("http client is required")
	}
	if cfg.Chunk < 1 || cfg.MaxAttempts < 1 || cfg.BaseBackoff <= 0 || cfg.MaxBackoff < cfg.BaseBackoff || cfg.ClaimTimeout <= 0 {
		return Result{}, fmt.Errorf("invalid delivery config")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Rand == nil {
		cfg.Rand = rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), uint64(time.Now().UnixNano()>>1)))
	}

	if err := reclaim(ctx, db, cfg.Now().Add(-cfg.ClaimTimeout)); err != nil {
		return Result{}, err
	}
	jobs, err := claim(ctx, db, cfg)
	if err != nil {
		return Result{}, err
	}

	var result Result
	for _, job := range jobs {
		if err := ctx.Err(); err != nil {
			if releaseErr := release(ctx, db, job.ID, "delivery interrupted"); releaseErr != nil {
				return result, releaseErr
			}
			return result, err
		}
		postErr := post(ctx, client, job, cfg.LoopbackHost)
		if ctx.Err() != nil {
			if releaseErr := release(ctx, db, job.ID, "delivery interrupted"); releaseErr != nil {
				return result, releaseErr
			}
			return result, ctx.Err()
		}
		if postErr == nil {
			if err := markDelivered(ctx, db, job.ID, cfg.Now()); err != nil {
				return result, err
			}
			result.Delivered++
			continue
		}
		if job.Attempts >= cfg.MaxAttempts {
			if err := deadLetter(ctx, db, job, postErr.Error()); err != nil {
				return result, err
			}
			result.Dead = append(result.Dead, job.ID)
			continue
		}
		next := cfg.Now().Add(cfg.backoff(job.Attempts))
		if err := scheduleRetry(ctx, db, job.ID, next, postErr.Error()); err != nil {
			return result, err
		}
		result.Retried++
	}
	return result, nil
}

// backoff doubles the base delay for each attempt, caps it, and picks an
// equal-jitter wait between half of that delay and the full delay.
func (c Config) backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	delay := c.BaseBackoff
	for i := 1; i < attempts; i++ {
		if delay > c.MaxBackoff/2 {
			delay = c.MaxBackoff
			break
		}
		delay *= 2
	}
	if delay > c.MaxBackoff {
		delay = c.MaxBackoff
	}
	half := delay / 2
	if half <= 0 || c.Rand == nil {
		return delay
	}
	return half + time.Duration(c.Rand.Int64N(int64(delay-half)+1))
}
