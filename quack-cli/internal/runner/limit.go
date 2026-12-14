package runner

import (
	"context"
	"time"
)

// WithLimit returns ctx with a deadline limit from now. A zero limit means no
// limit and returns ctx unchanged with a cancel function that does nothing.
func WithLimit(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	if limit == 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, limit)
}
