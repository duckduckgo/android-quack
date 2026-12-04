package main

import (
	"encoding/json"
	"math"
	"math/big"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNativeNumericDefaultsPreserveJSONValues(t *testing.T) {
	integer, ok := new(big.Int).SetString("123456789012345678901234567890", 10)
	require.True(t, ok)
	negativeZero, err := domain.NumberValue(math.Copysign(0, -1))
	require.NoError(t, err)
	cases := []struct {
		name  string
		value domain.Value
		want  string
	}{
		{name: "bigint", value: domain.BigIntValue(integer), want: "123456789012345678901234567890"},
		{name: "negative zero", value: negativeZero, want: "-0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := json.Marshal(defaultValue(tc.value))

			require.NoError(t, err)
			assert.Equal(t, tc.want, string(encoded))
		})
	}
}
