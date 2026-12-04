package tui

import (
	"math"
	"math/big"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNativeNumericArgumentDisplay(t *testing.T) {
	integer, ok := new(big.Int).SetString("123456789012345678901234567890", 10)
	require.True(t, ok)
	negativeZero, err := domain.NumberValue(math.Copysign(0, -1))
	require.NoError(t, err)
	cases := []struct {
		name     string
		argument domain.ResolvedArgument
		want     string
	}{
		{name: "bigint", argument: domain.ResolvedArgument{Value: domain.BigIntValue(integer)}, want: "123456789012345678901234567890"},
		{name: "negative zero", argument: domain.ResolvedArgument{Value: negativeZero}, want: "-0"},
		{name: "masked", argument: domain.ResolvedArgument{Value: domain.BigIntValue(integer), EnvironmentDerived: true}, want: "********"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text := displayArgument(tc.argument)

			assert.Equal(t, tc.want, text)
		})
	}
}
