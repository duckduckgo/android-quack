package runner_test

import (
	"context"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestZeroLimitHasNoDeadlineAndStillCancels(t *testing.T) {
	ctx, cancel := runner.WithLimit(context.Background(), 0)
	_, hasDeadline := ctx.Deadline()
	require.NoError(t, ctx.Err())

	cancel()

	assert.False(t, hasDeadline)
	assert.ErrorIs(t, ctx.Err(), context.Canceled)
}
