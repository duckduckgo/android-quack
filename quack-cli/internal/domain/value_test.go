package domain_test

import (
	"math"
	"strconv"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEmptyValueLiteralIsAbsent(t *testing.T) {
	var value domain.Value

	present := value.Present()
	kind := value.Kind()
	_, stringOK := value.AsString()
	_, listOK := value.AsStringList()

	assert.False(t, present)
	assert.Equal(t, domain.Kind(""), kind)
	assert.False(t, stringOK)
	assert.False(t, listOK)
}

func TestStringValuePreservesLiteralContent(t *testing.T) {
	const text = " \t${TOKEN} [] café\n"

	value, err := domain.StringValue(text)

	require.NoError(t, err)
	got, ok := value.AsString()
	require.True(t, ok)
	assert.True(t, value.Present())
	assert.Equal(t, domain.StringKind, value.Kind())
	assert.Equal(t, text, got)
}

func TestStringValueRejectsInvalidUTF8(t *testing.T) {
	text := "\xffsecret"

	value, err := domain.StringValue(text)

	assertValidationError(t, err, domain.InvalidValueCategory, "", "value")
	assert.False(t, value.Present())
}

func TestIntValuePreservesSigned32BitLimits(t *testing.T) {
	inputs := []int32{
		math.MinInt32,
		-1,
		0,
		math.MaxInt32,
	}

	for _, want := range inputs {
		t.Run(strconv.FormatInt(int64(want), 10), func(t *testing.T) {
			input := int64(want)

			value, err := domain.IntValue(input)

			require.NoError(t, err)
			got, ok := value.AsInt()
			require.True(t, ok)
			assert.True(t, value.Present())
			assert.Equal(t, domain.IntKind, value.Kind())
			assert.Equal(t, want, got)
		})
	}
}

func TestIntValueRejectsOverflowBeforeNarrowing(t *testing.T) {
	inputs := []int64{
		math.MinInt32 - 1,
		math.MaxInt32 + 1,
		math.MinInt64,
		math.MaxInt64,
	}

	for _, input := range inputs {
		t.Run(strconv.FormatInt(input, 10), func(t *testing.T) {
			value, err := domain.IntValue(input)

			assertValidationError(t, err, domain.InvalidValueCategory, "", "value")
			assert.False(t, value.Present())
		})
	}
}

func TestLongValuePreservesExactIntegers(t *testing.T) {
	inputs := []int64{
		math.MinInt64,
		-9007199254740993,
		0,
		9007199254740993,
		math.MaxInt64,
	}

	for _, want := range inputs {
		t.Run(strconv.FormatInt(want, 10), func(t *testing.T) {
			value := domain.LongValue(want)
			got, ok := value.AsLong()

			require.True(t, ok)
			assert.True(t, value.Present())
			assert.Equal(t, domain.LongKind, value.Kind())
			assert.Equal(t, want, got)
		})
	}
}

func TestDoubleValuePreservesFiniteValues(t *testing.T) {
	inputs := []float64{
		-math.MaxFloat64,
		-math.SmallestNonzeroFloat64,
		0,
		math.SmallestNonzeroFloat64,
		math.MaxFloat64,
	}

	for _, want := range inputs {
		value, err := domain.DoubleValue(want)

		require.NoError(t, err)
		got, ok := value.AsDouble()
		require.True(t, ok)
		assert.True(t, value.Present())
		assert.Equal(t, domain.DoubleKind, value.Kind())
		assert.Equal(t, want, got)
	}
}

func TestDoubleValuePreservesNegativeZero(t *testing.T) {
	input := math.Copysign(0, -1)

	value, err := domain.DoubleValue(input)

	require.NoError(t, err)
	got, ok := value.AsDouble()
	require.True(t, ok)
	assert.Equal(t, float64(0), got)
	assert.True(t, math.Signbit(got))
}

func TestDoubleValueRejectsNonfiniteNumbers(t *testing.T) {
	inputs := []float64{
		math.NaN(),
		math.Inf(1),
		math.Inf(-1),
	}

	for _, input := range inputs {
		value, err := domain.DoubleValue(input)

		assertValidationError(t, err, domain.InvalidValueCategory, "", "value")
		assert.False(t, value.Present())
	}
}

func TestBoolValuePreservesFalseAsPresent(t *testing.T) {
	input := false

	value := domain.BoolValue(input)
	got, ok := value.AsBool()

	require.True(t, ok)
	assert.True(t, value.Present())
	assert.Equal(t, domain.BoolKind, value.Kind())
	assert.False(t, got)
}

func TestBoolValuePreservesTrue(t *testing.T) {
	input := true

	value := domain.BoolValue(input)
	got, ok := value.AsBool()

	require.True(t, ok)
	assert.True(t, got)
}

func TestStringListValuePreservesOrderAndLiteralItems(t *testing.T) {
	items := []string{
		"",
		" \t",
		"${TOKEN}",
		"é",
		"a,b",
		"[\"q\"]",
		"é",
	}

	value, err := domain.StringListValue(items)

	require.NoError(t, err)
	got, ok := value.AsStringList()
	require.True(t, ok)
	assert.True(t, value.Present())
	assert.Equal(t, domain.StringListKind, value.Kind())
	assert.Equal(t, items, got)
}

func TestNilStringListIsPresentEmpty(t *testing.T) {
	var items []string

	value, err := domain.StringListValue(items)

	require.NoError(t, err)
	got, ok := value.AsStringList()
	require.True(t, ok)
	assert.True(t, value.Present())
	assert.Equal(t, domain.StringListKind, value.Kind())
	assert.Len(t, got, 0)
}

func TestStringListValueRejectsInvalidUTF8Item(t *testing.T) {
	items := []string{
		"valid",
		"\xffsecret",
	}

	value, err := domain.StringListValue(items)

	assertValidationError(t, err, domain.InvalidValueCategory, "", "value")
	assert.False(t, value.Present())
}

func TestStringListCopiesConstructorInput(t *testing.T) {
	input := []string{
		"original",
	}
	value := listValue(t, input)

	input[0] = "changed"

	got, ok := value.AsStringList()
	require.True(t, ok)
	assert.Equal(t, []string{
		"original",
	}, got)
}

func TestStringListCopiesGetterOutput(t *testing.T) {
	value := listValue(t, []string{
		"original",
	})
	output, ok := value.AsStringList()
	require.True(t, ok)

	output[0] = "changed"

	got, ok := value.AsStringList()
	require.True(t, ok)
	assert.Equal(t, []string{
		"original",
	}, got)
}

func TestWrongKindAccessorsReportMismatch(t *testing.T) {
	t.Run("long as int", func(t *testing.T) {
		value := longValue(t, math.MaxInt64)

		got, ok := value.AsInt()

		assert.False(t, ok)
		assert.Equal(t, int32(0), got)
	})
	t.Run("long as string", func(t *testing.T) {
		value := longValue(t, 42)

		got, ok := value.AsString()

		assert.False(t, ok)
		assert.Equal(t, "", got)
	})
	t.Run("string as long", func(t *testing.T) {
		value := stringValue(t, "secret")

		got, ok := value.AsLong()

		assert.False(t, ok)
		assert.Equal(t, int64(0), got)
	})
	t.Run("long as double", func(t *testing.T) {
		value := longValue(t, 42)

		got, ok := value.AsDouble()

		assert.False(t, ok)
		assert.Equal(t, float64(0), got)
	})
	t.Run("long as bool", func(t *testing.T) {
		value := longValue(t, 42)

		got, ok := value.AsBool()

		assert.False(t, ok)
		assert.False(t, got)
	})
	t.Run("string as list", func(t *testing.T) {
		value := stringValue(t, "secret")

		got, ok := value.AsStringList()

		assert.False(t, ok)
		assert.Nil(t, got)
	})
}
