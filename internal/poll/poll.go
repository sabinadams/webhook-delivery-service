package poll

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// Context cancels when the process receives SIGINT or SIGTERM.
func Context() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// Run calls fn until ctx is canceled. A true result runs fn again immediately.
// A false result waits interval, or returns if ctx is already canceled.
func Run(ctx context.Context, interval time.Duration, fn func(context.Context) bool) {
	for {
		if fn(ctx) {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}
