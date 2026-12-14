package runner

import (
	"context"
	"time"
)

// WithLimit returns a cancelable child of ctx with a deadline limit from now.
// A zero limit means no deadline. The limit must not be negative.
func WithLimit(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	if limit == 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, limit)
}
