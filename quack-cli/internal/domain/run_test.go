package domain_test

import (
	"testing"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
)

func TestShortDuration(t *testing.T) {
	for _, tc := range []struct {
		duration time.Duration
		expected string
	}{
		{0, "0ms"},
		{340 * time.Millisecond, "340ms"},
		{999 * time.Millisecond, "999ms"},
		{time.Second, "1s"},
		{1240 * time.Millisecond, "1.2s"},
		{5 * time.Second, "5s"},
		{59960 * time.Millisecond, "1m00s"},
		{65 * time.Second, "1m05s"},
		{61*time.Minute + 5*time.Second, "61m05s"},
	} {
		t.Run(tc.expected, func(t *testing.T) {
			assert.Equal(t, tc.expected, domain.ShortDuration(tc.duration))
		})
	}
}
