package domain_test

import (
	"encoding/json"
	"math"
	"math/big"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBigIntValueCopiesBothDirections(t *testing.T) {
	original, ok := new(big.Int).SetString("123456789012345678901234567890", 10)
	require.True(t, ok)
	value := domain.BigIntValue(original)

	original.SetInt64(9)
	first, present := value.AsBigInt()
	require.True(t, present)
	first.SetInt64(8)
	second, present := value.AsBigInt()

	require.True(t, present)
	assert.Equal(t, "123456789012345678901234567890", second.String())
}

func TestNumberRejectsNonfiniteValues(t *testing.T) {
	for _, number := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		_, err := domain.NumberValue(number)

		assertValidationError(t, err, domain.InvalidValueCategory, "", "value")
	}
}

func TestNumberDefaultPreservesNegativeZero(t *testing.T) {
	value, err := domain.NumberValue(math.Copysign(0, -1))
	require.NoError(t, err)
	p := parameter(t, domain.ParameterSpec{Name: "amount", Kind: domain.NumberKind, Default: value})

	resolved, problems := domain.ResolveArguments([]domain.Parameter{p}, nil, domain.ArgumentContext{})

	require.Empty(t, problems)
	number, ok := resolved["amount"].Value.AsNumber()
	require.True(t, ok)
	assert.True(t, math.Signbit(number))
	assert.Equal(t, domain.DefaultSource, resolved["amount"].Source)
}

func TestNativeNumericResolution(t *testing.T) {
	cases := []struct {
		name    string
		kind    domain.Kind
		input   domain.Input
		want    string
		invalid bool
	}{
		{
			name:  "bigint text",
			kind:  domain.BigIntKind,
			input: domain.TextInput("123456789012345678901234567890"),
			want:  "123456789012345678901234567890",
		},
		{
			name:  "bigint JSON",
			kind:  domain.BigIntKind,
			input: domain.LiteralInput(json.Number("-123456789012345678901234567890")),
			want:  "-123456789012345678901234567890",
		},
		{
			name:  "bigint safe number",
			kind:  domain.BigIntKind,
			input: domain.LiteralInput(float64(9007199254740991)),
			want:  "9007199254740991",
		},
		{name: "bigint unsafe number", kind: domain.BigIntKind, input: domain.LiteralInput(float64(9007199254740992)), invalid: true},
		{name: "bigint fraction", kind: domain.BigIntKind, input: domain.LiteralInput(1.5), invalid: true},
		{name: "bigint JSON fraction", kind: domain.BigIntKind, input: domain.LiteralInput(json.Number("1.5")), invalid: true},
		{
			name:  "safe bigint to number",
			kind:  domain.NumberKind,
			input: domain.LiteralInput(domain.BigIntValue(big.NewInt(9007199254740991))),
			want:  "9007199254740991",
		},
		{
			name:    "unsafe bigint to number",
			kind:    domain.NumberKind,
			input:   domain.LiteralInput(domain.BigIntValue(big.NewInt(9007199254740992))),
			invalid: true,
		},
		{name: "number text", kind: domain.NumberKind, input: domain.TextInput("1.25"), want: "1.25"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := parameter(t, domain.ParameterSpec{Name: "amount", Kind: tc.kind})

			resolved, problems := domain.ResolveArguments(
				[]domain.Parameter{p},
				map[string]domain.Input{"amount": tc.input},
				domain.ArgumentContext{},
			)

			if tc.invalid {
				assert.Equal(t, []domain.ArgumentProblem{
					{Category: domain.InvalidValueCategory, Parameter: "amount", Field: "value", Source: domain.ExplicitSource},
				}, problems)
				assert.Empty(t, resolved)
				return
			}
			require.Empty(t, problems)
			if tc.kind == domain.BigIntKind {
				integer, ok := resolved["amount"].Value.AsBigInt()
				require.True(t, ok)
				assert.Equal(t, tc.want, integer.String())
			} else {
				number, ok := resolved["amount"].Value.AsNumber()
				require.True(t, ok)
				encoded, err := json.Marshal(number)
				require.NoError(t, err)
				assert.Equal(t, tc.want, string(encoded))
			}
		})
	}
}

func TestActionRejectsRecipeNumericKinds(t *testing.T) {
	for _, kind := range []domain.Kind{domain.NumberKind, domain.BigIntKind} {
		p := parameter(t, domain.ParameterSpec{Name: "amount", Kind: kind})
		spec := domain.CapabilitySpec{ID: capabilityID(t, domain.ActionKind, "inspect"), Source: "app", Parameters: []domain.Parameter{p}}

		_, err := domain.NewCapability(spec)

		var problem *domain.CapabilityError
		require.ErrorAs(t, err, &problem)
		assert.Equal(t, domain.InvalidCapabilityParameter, problem.Code)
		assert.Equal(t, "amount", problem.Parameter)
	}
}

func TestNativeBigIntSuppliesAndroidIntegerParametersWithoutNarrowing(t *testing.T) {
	cases := []struct {
		name  string
		kind  domain.Kind
		text  string
		valid bool
	}{
		{"int maximum", domain.IntKind, "2147483647", true},
		{"int overflow", domain.IntKind, "2147483648", false},
		{"long maximum", domain.LongKind, "9223372036854775807", true},
		{"long minimum", domain.LongKind, "-9223372036854775808", true},
		{"long overflow", domain.LongKind, "9223372036854775808", false},
		{"safe double", domain.DoubleKind, "9007199254740991", true},
		{"unsafe double", domain.DoubleKind, "9007199254740992", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			integer, ok := new(big.Int).SetString(tc.text, 10)
			require.True(t, ok)
			parameter, err := domain.NewParameter(domain.ParameterSpec{Name: "value", Kind: tc.kind})
			require.NoError(t, err)

			_, problems := domain.ResolveArguments(
				[]domain.Parameter{parameter},
				map[string]domain.Input{"value": domain.LiteralInput(integer)},
				domain.ArgumentContext{},
			)

			if tc.valid {
				assert.Empty(t, problems)
			} else {
				require.Len(t, problems, 1)
				assert.Equal(t, domain.InvalidValueCategory, problems[0].Category)
			}
		})
	}
}
