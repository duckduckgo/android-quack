package domain_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type enumCasingCase struct {
	Choice     string `json:"choice"`
	Input      string `json:"input"`
	Matches    bool   `json:"matches"`
	WireChoice string `json:"wire_choice"`
}

func enumCasingCases(t *testing.T) []enumCasingCase {
	t.Helper()
	data, err := os.ReadFile("../../../test-data/protocol/enum-casing.json")
	require.NoError(t, err)
	var cases []enumCasingCase
	require.NoError(t, json.Unmarshal(data, &cases))
	return cases
}

func stringValue(t *testing.T, text string) domain.Value {
	t.Helper()
	value, err := domain.StringValue(text)
	require.NoError(t, err)
	return value
}

func intValue(t *testing.T, number int64) domain.Value {
	t.Helper()
	value, err := domain.IntValue(number)
	require.NoError(t, err)
	return value
}

func longValue(t *testing.T, number int64) domain.Value {
	t.Helper()
	return domain.LongValue(number)
}

func doubleValue(t *testing.T, number float64) domain.Value {
	t.Helper()
	value, err := domain.DoubleValue(number)
	require.NoError(t, err)
	return value
}

func boolValue(t *testing.T, boolean bool) domain.Value {
	t.Helper()
	return domain.BoolValue(boolean)
}

func listValue(t *testing.T, items []string) domain.Value {
	t.Helper()
	value, err := domain.StringListValue(items)
	require.NoError(t, err)
	return value
}

func validParameterSpec(kind domain.Kind) domain.ParameterSpec {
	spec := domain.ParameterSpec{
		Name: "input",
		Kind: kind,
	}
	if kind == domain.EnumKind {
		spec.Choices = []string{
			"choice",
		}
	}
	return spec
}

func parameter(t *testing.T, spec domain.ParameterSpec) domain.Parameter {
	t.Helper()
	p, err := domain.NewParameter(spec)
	require.NoError(t, err)
	return p
}

func assertValidationError(t *testing.T, err error, category domain.ErrorCategory, name string, field string) {
	t.Helper()
	var problem *domain.ValidationError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, category, problem.Category)
	assert.Equal(t, name, problem.Parameter)
	assert.Equal(t, field, problem.Field)
}

func capabilityID(t *testing.T, kind domain.CapabilityKind, name string) domain.CapabilityID {
	t.Helper()
	id, err := domain.NewCapabilityID(kind, name)
	require.NoError(t, err)
	return id
}

func capability(t *testing.T, spec domain.CapabilitySpec) domain.Capability {
	t.Helper()
	definition, err := domain.NewCapability(spec)
	require.NoError(t, err)
	return definition
}

func catalog(t *testing.T, definitions []domain.Capability) domain.Catalog {
	t.Helper()
	result, err := domain.NewCatalog(definitions)
	require.NoError(t, err)
	return result
}
