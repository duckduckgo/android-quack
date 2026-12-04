package domain_test

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTextAndLiteralArgumentsResolveEquivalentValues(t *testing.T) {
	cases := []struct {
		name string
		kind domain.Kind
		text string
		raw  any
		want domain.Value
	}{
		{
			"string",
			domain.StringKind,
			" [] ",
			" [] ",
			stringValue(t, " [] "),
		},
		{
			"int minimum",
			domain.IntKind,
			"-2147483648",
			json.Number("-2147483648"),
			intValue(t, math.MinInt32),
		},
		{
			"int maximum",
			domain.IntKind,
			"2147483647",
			int32(math.MaxInt32),
			intValue(t, math.MaxInt32),
		},
		{
			"long minimum",
			domain.LongKind,
			"-9223372036854775808",
			json.Number("-9223372036854775808"),
			longValue(t, math.MinInt64),
		},
		{
			"long maximum",
			domain.LongKind,
			"9223372036854775807",
			int64(math.MaxInt64),
			longValue(t, math.MaxInt64),
		},
		{
			"double",
			domain.DoubleKind,
			"1.25e2",
			json.Number("1.25e2"),
			doubleValue(t, 125),
		},
		{
			"boolean",
			domain.BoolKind,
			"false",
			false,
			boolValue(t, false),
		},
		{
			"list",
			domain.StringListKind,
			`[""," a ","quote\"","a,b","]"]`,
			[]any{
				"",
				" a ",
				"quote\"",
				"a,b",
				"]",
			},
			listValue(t, []string{
				"",
				" a ",
				"quote\"",
				"a,b",
				"]",
			}),
		},
		{
			"empty list",
			domain.StringListKind,
			"[]",
			[]string{},
			listValue(t, []string{}),
		},
		{
			"enum",
			domain.EnumKind,
			"CHOICE",
			"CHOICE",
			stringValue(t, "CHOICE"),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := parameter(t, validParameterSpec(tc.kind))
			want := map[string]domain.ResolvedArgument{
				"input": {
					Value:  tc.want,
					Source: domain.ExplicitSource,
				},
			}

			text, textProblems := domain.ResolveArguments([]domain.Parameter{
				p,
			}, map[string]domain.Input{
				"input": domain.TextInput(tc.text),
			}, domain.ArgumentContext{})
			literal, literalProblems := domain.ResolveArguments([]domain.Parameter{
				p,
			}, map[string]domain.Input{
				"input": domain.LiteralInput(tc.raw),
			}, domain.ArgumentContext{})

			require.Empty(t, textProblems)
			require.Empty(t, literalProblems)
			assert.Equal(t, want, text)
			assert.Equal(t, want, literal)
		})
	}
}

func TestEquivalentInvalidInputsHaveSameStructuredProblem(t *testing.T) {
	cases := []struct {
		name string
		kind domain.Kind
		text string
		raw  any
	}{
		{
			"int underflow",
			domain.IntKind,
			"-2147483649",
			json.Number("-2147483649"),
		},
		{
			"int overflow",
			domain.IntKind,
			"2147483648",
			json.Number("2147483648"),
		},
		{
			"long underflow",
			domain.LongKind,
			"-9223372036854775809",
			json.Number("-9223372036854775809"),
		},
		{
			"long overflow",
			domain.LongKind,
			"9223372036854775808",
			json.Number("9223372036854775808"),
		},
		{
			"integer decimal",
			domain.LongKind,
			"1.0",
			json.Number("1.0"),
		},
		{
			"integer exponent",
			domain.LongKind,
			"1e2",
			json.Number("1e2"),
		},
		{
			"double overflow",
			domain.DoubleKind,
			"1e999",
			json.Number("1e999"),
		},
		{
			"null list",
			domain.StringListKind,
			"null",
			nil,
		},
		{
			"null item",
			domain.StringListKind,
			"[null]",
			[]any{
				nil,
			},
		},
		{
			"number item",
			domain.StringListKind,
			"[1]",
			[]any{
				json.Number("1"),
			},
		},
		{
			"nested list",
			domain.StringListKind,
			"[[]]",
			[]any{
				[]any{},
			},
		},
		{
			"object list",
			domain.StringListKind,
			"{}",
			map[string]any{},
		},
		{
			"undeclared enum choice",
			domain.EnumKind,
			"other",
			"other",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := parameter(t, validParameterSpec(tc.kind))
			want := []domain.ArgumentProblem{
				{
					Category:  domain.InvalidValueCategory,
					Parameter: "input",
					Field:     "value",
					Source:    domain.ExplicitSource,
				},
			}

			text, textProblems := domain.ResolveArguments([]domain.Parameter{
				p,
			}, map[string]domain.Input{
				"input": domain.TextInput(tc.text),
			}, domain.ArgumentContext{})
			literal, literalProblems := domain.ResolveArguments([]domain.Parameter{
				p,
			}, map[string]domain.Input{
				"input": domain.LiteralInput(tc.raw),
			}, domain.ArgumentContext{})

			assert.Empty(t, text)
			assert.Empty(t, literal)
			assert.Equal(t, want, textProblems)
			assert.Equal(t, want, literalProblems)
		})
	}
}

func TestInvalidTextDoesNotCoerceOrRepairValues(t *testing.T) {
	cases := []struct {
		kind domain.Kind
		text string
	}{
		{
			domain.BoolKind,
			"TRUE",
		},
		{
			domain.BoolKind,
			"1",
		},
		{
			domain.StringListKind,
			"a,b",
		},
		{
			domain.StringListKind,
			"",
		},
		{
			domain.StringListKind,
			`["a"] ["b"]`,
		},
		{
			domain.StringListKind,
			`["\ud800"]`,
		},
		{
			domain.StringListKind,
			string([]byte{
				'[',
				'"',
				0xff,
				'"',
				']',
			}),
		},
		{
			domain.StringKind,
			string([]byte{
				0xff,
			}),
		},
		{
			domain.IntKind,
			" 1",
		},
	}
	for _, tc := range cases {
		t.Run(string(tc.kind)+tc.text, func(t *testing.T) {
			p := parameter(t, validParameterSpec(tc.kind))

			result, problems := domain.ResolveArguments([]domain.Parameter{
				p,
			}, map[string]domain.Input{
				"input": domain.TextInput(tc.text),
			}, domain.ArgumentContext{})

			assert.Empty(t, result)
			assert.Equal(t, []domain.ArgumentProblem{
				{
					Category:  domain.InvalidValueCategory,
					Parameter: "input",
					Field:     "value",
					Source:    domain.ExplicitSource,
				},
			}, problems)
		})
	}
}

func TestLiteralNumbersDoNotSilentlyLoseInformation(t *testing.T) {
	cases := []struct {
		name string
		kind domain.Kind
		raw  any
	}{
		{
			"float integer",
			domain.LongKind,
			float64(1),
		},
		{
			"string integer",
			domain.IntKind,
			"1",
		},
		{
			"string boolean",
			domain.BoolKind,
			"true",
		},
		{
			"plus JSON number",
			domain.LongKind,
			json.Number("+1"),
		},
		{
			"leading zero JSON number",
			domain.LongKind,
			json.Number("01"),
		},
		{
			"invalid JSON number",
			domain.DoubleKind,
			json.Number("NaN"),
		},
		{
			"infinite double",
			domain.DoubleKind,
			math.Inf(1),
		},
		{
			"NaN double",
			domain.DoubleKind,
			math.NaN(),
		},
		{
			"string double",
			domain.DoubleKind,
			"1.0",
		},
		{
			"null string",
			domain.StringKind,
			nil,
		},
		{
			"absent value",
			domain.StringKind,
			domain.Value{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := parameter(t, validParameterSpec(tc.kind))

			result, problems := domain.ResolveArguments([]domain.Parameter{
				p,
			}, map[string]domain.Input{
				"input": domain.LiteralInput(tc.raw),
			}, domain.ArgumentContext{})

			assert.Empty(t, result)
			assert.Equal(t, []domain.ArgumentProblem{
				{
					Category:  domain.InvalidValueCategory,
					Parameter: "input",
					Field:     "value",
					Source:    domain.ExplicitSource,
				},
			}, problems)
		})
	}
}

func TestArgumentFallbackPrecedenceAndSources(t *testing.T) {
	spec := validParameterSpec(domain.StringKind)
	spec.Environment = "BOUND"
	spec.Default = stringValue(t, "default")
	p := parameter(t, spec)
	cases := []struct {
		name        string
		inputs      map[string]domain.Input
		environment map[string]string
		want        domain.ResolvedArgument
	}{
		{
			"explicit empty",
			map[string]domain.Input{
				"input": domain.TextInput(""),
			},
			map[string]string{
				"BOUND": "environment",
			},
			domain.ResolvedArgument{
				Value:  stringValue(t, ""),
				Source: domain.ExplicitSource,
			},
		},
		{
			"environment",
			nil,
			map[string]string{
				"BOUND": "environment",
			},
			domain.ResolvedArgument{
				Value:              stringValue(t, "environment"),
				Source:             domain.EnvironmentSource,
				EnvironmentDerived: true,
			},
		},
		{
			"default after empty environment",
			nil,
			map[string]string{
				"BOUND": "",
			},
			domain.ResolvedArgument{
				Value:  stringValue(t, "default"),
				Source: domain.DefaultSource,
			},
		},
		{
			"default after unset environment",
			nil,
			nil,
			domain.ResolvedArgument{
				Value:  stringValue(t, "default"),
				Source: domain.DefaultSource,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			argumentContext := domain.ArgumentContext{
				Environment: tc.environment,
			}

			result, problems := domain.ResolveArguments([]domain.Parameter{
				p,
			}, tc.inputs, argumentContext)

			require.Empty(t, problems)
			assert.Equal(t, map[string]domain.ResolvedArgument{
				"input": tc.want,
			}, result)
		})
	}
}

func TestInvalidChosenValueDoesNotUseFallback(t *testing.T) {
	spec := validParameterSpec(domain.IntKind)
	spec.Environment = "BOUND"
	spec.Default = intValue(t, 7)
	p := parameter(t, spec)
	cases := []struct {
		name            string
		inputs          map[string]domain.Input
		argumentContext domain.ArgumentContext
		source          domain.ArgumentSource
	}{
		{
			"explicit",
			map[string]domain.Input{
				"input": domain.TextInput("secret"),
			},
			domain.ArgumentContext{
				Environment: map[string]string{
					"BOUND": "2",
				},
			},
			domain.ExplicitSource,
		},
		{
			"environment",
			nil,
			domain.ArgumentContext{
				Environment: map[string]string{
					"BOUND": "secret",
				},
			},
			domain.EnvironmentSource,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := []domain.ArgumentProblem{
				{
					Category:  domain.InvalidValueCategory,
					Parameter: "input",
					Field:     "value",
					Source:    tc.source,
				},
			}

			result, problems := domain.ResolveArguments([]domain.Parameter{
				p,
			}, tc.inputs, tc.argumentContext)

			assert.Empty(t, result)
			require.Equal(t, want, problems)
			assert.NotContains(t, problems[0].Error(), "secret")
		})
	}
}

func TestOptionalAbsenceAndRequiredEmptyListRemainDistinct(t *testing.T) {
	optional := parameter(t, validParameterSpec(domain.StringKind))
	requiredSpec := validParameterSpec(domain.StringListKind)
	requiredSpec.Name = "required"
	requiredSpec.Required = true
	required := parameter(t, requiredSpec)
	inputs := map[string]domain.Input{
		"required": domain.LiteralInput([]string{}),
	}
	want := map[string]domain.ResolvedArgument{
		"input": {
			Source: domain.AbsentSource,
		},
		"required": {
			Value:  listValue(t, []string{}),
			Source: domain.ExplicitSource,
		},
	}

	result, problems := domain.ResolveArguments([]domain.Parameter{
		optional,
		required,
	}, inputs, domain.ArgumentContext{})

	require.Empty(t, problems)
	assert.Equal(t, want, result)
}

func TestMissingRequiredArgumentHasNamedProblem(t *testing.T) {
	spec := validParameterSpec(domain.StringKind)
	spec.Required = true
	p := parameter(t, spec)

	result, problems := domain.ResolveArguments([]domain.Parameter{
		p,
	}, nil, domain.ArgumentContext{})

	assert.Empty(t, result)
	assert.Equal(t, []domain.ArgumentProblem{
		{
			Category:  domain.MissingValueCategory,
			Parameter: "input",
			Field:     "value",
			Source:    domain.AbsentSource,
		},
	}, problems)
}

func TestExpansionPreservesListStructureAndExpandsOnlyOnce(t *testing.T) {
	p := parameter(t, validParameterSpec(domain.StringListKind))
	argumentContext := domain.ArgumentContext{
		Environment: map[string]string{
			"EMPTY":         "",
			"NESTED":        "${UNSET}",
			"INJECT":        "\",\"x\"]",
			"DEVICE_SERIAL": "host",
		},
		TargetVariables: map[string]string{
			"DEVICE_SERIAL": "selected",
		},
	}
	text := `["${EMPTY}","$${UNSET}","${NESTED}","${INJECT}","${DEVICE_SERIAL}"]`
	want := map[string]domain.ResolvedArgument{
		"input": {
			Value: listValue(t, []string{
				"",
				"${UNSET}",
				"${UNSET}",
				"\",\"x\"]",
				"selected",
			}),
			Source:             domain.ExplicitSource,
			EnvironmentDerived: true,
		},
	}

	textResult, textProblems := domain.ResolveArguments([]domain.Parameter{
		p,
	}, map[string]domain.Input{
		"input": domain.TextInput(text),
	}, argumentContext)

	require.Empty(t, textProblems)
	assert.Equal(t, want, textResult)
}

func TestScalarTextExpandsBeforeNumericParsing(t *testing.T) {
	p := parameter(t, validParameterSpec(domain.LongKind))
	argumentContext := domain.ArgumentContext{
		Environment: map[string]string{
			"NUMBER": "9223372036854775807",
		},
	}

	result, problems := domain.ResolveArguments([]domain.Parameter{
		p,
	}, map[string]domain.Input{
		"input": domain.TextInput("${NUMBER}"),
	}, argumentContext)

	require.Empty(t, problems)
	assert.Equal(t, map[string]domain.ResolvedArgument{
		"input": {
			Value:              longValue(t, math.MaxInt64),
			Source:             domain.ExplicitSource,
			EnvironmentDerived: true,
		},
	}, result)
}

func TestFallbackAndProgrammaticValuesRemainLiteral(t *testing.T) {
	spec := validParameterSpec(domain.StringKind)
	spec.Environment = "DEVICE_SERIAL"
	spec.Default = stringValue(t, "${DEFAULT}")
	p := parameter(t, spec)
	cases := []struct {
		name            string
		inputs          map[string]domain.Input
		argumentContext domain.ArgumentContext
		want            string
		source          domain.ArgumentSource
	}{
		{
			"literal",
			map[string]domain.Input{
				"input": domain.LiteralInput("${UNSET}"),
			},
			domain.ArgumentContext{},
			"${UNSET}",
			domain.ExplicitSource,
		},
		{
			"literal value",
			map[string]domain.Input{
				"input": domain.LiteralInput(stringValue(t, "${UNSET}")),
			},
			domain.ArgumentContext{},
			"${UNSET}",
			domain.ExplicitSource,
		},
		{
			"host binding",
			nil,
			domain.ArgumentContext{
				Environment: map[string]string{
					"DEVICE_SERIAL": "${HOST}",
				},
				TargetVariables: map[string]string{
					"DEVICE_SERIAL": "selected",
				},
			},
			"${HOST}",
			domain.EnvironmentSource,
		},
		{
			"default",
			nil,
			domain.ArgumentContext{},
			"${DEFAULT}",
			domain.DefaultSource,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := map[string]domain.ResolvedArgument{
				"input": {
					Value:              stringValue(t, tc.want),
					Source:             tc.source,
					EnvironmentDerived: tc.source == domain.EnvironmentSource,
				},
			}

			result, problems := domain.ResolveArguments([]domain.Parameter{
				p,
			}, tc.inputs, tc.argumentContext)

			require.Empty(t, problems)
			assert.Equal(t, want, result)
		})
	}
}

func TestExpansionProblemsIdentifyVariablesWithoutContents(t *testing.T) {
	p := parameter(t, validParameterSpec(domain.StringKind))
	cases := []struct {
		text     string
		category domain.ErrorCategory
		variable string
	}{
		{
			"prefix secret ${MISSING}",
			domain.UnsetVariableCategory,
			"MISSING",
		},
		{
			"${DEVICE_SERIAL}",
			domain.UnsetVariableCategory,
			"DEVICE_SERIAL",
		},
		{
			"secret ${NO",
			domain.InvalidExpansionCategory,
			"",
		},
		{
			"secret ${BAD-NAME}",
			domain.InvalidExpansionCategory,
			"",
		},
	}
	for _, tc := range cases {
		t.Run(tc.text, func(t *testing.T) {
			argumentContext := domain.ArgumentContext{
				Environment: map[string]string{
					"DEVICE_SERIAL": "host",
				},
				TargetVariables: map[string]string{
					"DEVICE_SERIAL": "",
				},
			}

			result, problems := domain.ResolveArguments([]domain.Parameter{
				p,
			}, map[string]domain.Input{
				"input": domain.TextInput(tc.text),
			}, argumentContext)

			assert.Empty(t, result)
			require.Equal(t, []domain.ArgumentProblem{
				{
					Category:  tc.category,
					Parameter: "input",
					Field:     "value",
					Variable:  tc.variable,
					Source:    domain.ExplicitSource,
				},
			}, problems)
			assert.NotContains(t, problems[0].Error(), "secret")
		})
	}
}

func TestParseTextArgumentsPreservesEqualsAndExplicitEmpty(t *testing.T) {
	tokens := []string{
		"input=a=b",
		"empty=",
	}
	first := validParameterSpec(domain.StringKind)
	second := validParameterSpec(domain.StringKind)
	second.Name = "empty"
	parameters := []domain.Parameter{
		parameter(t, first),
		parameter(t, second),
	}
	want := map[string]domain.ResolvedArgument{
		"input": {
			Value:  stringValue(t, "a=b"),
			Source: domain.ExplicitSource,
		},
		"empty": {
			Value:  stringValue(t, ""),
			Source: domain.ExplicitSource,
		},
	}

	inputs, parseProblems := domain.ParseTextArguments(tokens)
	result, problems := domain.ResolveArguments(parameters, inputs, domain.ArgumentContext{})

	require.Empty(t, parseProblems)
	require.Empty(t, problems)
	assert.Equal(t, want, result)
}

func TestParseTextArgumentsRejectsDuplicatesAndMalformedTokens(t *testing.T) {
	tokens := []string{
		"input=secret",
		"input=other",
		"no-equals",
		"=secret",
		"-name=x",
		"bad name=x",
	}
	want := []domain.ArgumentProblem{
		{
			Category:  domain.DuplicateArgumentCategory,
			Parameter: "input",
			Field:     "argument",
		},
		{
			Category: domain.MalformedArgumentCategory,
			Field:    "argument",
		},
		{
			Category: domain.MalformedArgumentCategory,
			Field:    "argument",
		},
		{
			Category: domain.MalformedArgumentCategory,
			Field:    "argument",
		},
		{
			Category: domain.MalformedArgumentCategory,
			Field:    "argument",
		},
	}

	inputs, problems := domain.ParseTextArguments(tokens)

	assert.Nil(t, inputs)
	assert.Equal(t, want, problems)
	for _, problem := range problems {
		assert.NotContains(t, problem.Error(), "secret")
	}
}

func TestResolutionRejectsInvalidDefinitionsAndReturnsStablePartialResults(t *testing.T) {
	duplicate := parameter(t, validParameterSpec(domain.StringKind))
	missingSpec := validParameterSpec(domain.StringKind)
	missingSpec.Name = "missing"
	missingSpec.Required = true
	goodSpec := validParameterSpec(domain.BoolKind)
	goodSpec.Name = "good"
	parameters := []domain.Parameter{
		{},
		duplicate,
		duplicate,
		parameter(t, missingSpec),
		parameter(t, goodSpec),
	}
	inputs := map[string]domain.Input{
		"z":     domain.TextInput("secret"),
		"a":     domain.TextInput("secret"),
		"input": domain.TextInput("ignored"),
		"good":  domain.LiteralInput(true),
	}
	wantResult := map[string]domain.ResolvedArgument{
		"good": {
			Value:  boolValue(t, true),
			Source: domain.ExplicitSource,
		},
	}
	want := []domain.ArgumentProblem{
		{
			Category: domain.InvalidParameterCategory,
			Field:    "parameter",
		},
		{
			Category:  domain.DuplicateParameterCategory,
			Parameter: "input",
			Field:     "parameter",
		},
		{
			Category:  domain.UnknownArgumentCategory,
			Parameter: "a",
			Field:     "argument",
		},
		{
			Category:  domain.UnknownArgumentCategory,
			Parameter: "z",
			Field:     "argument",
		},
		{
			Category:  domain.MissingValueCategory,
			Parameter: "missing",
			Field:     "value",
			Source:    domain.AbsentSource,
		},
	}

	result, problems := domain.ResolveArguments(parameters, inputs, domain.ArgumentContext{})

	assert.Equal(t, want, problems)
	assert.Equal(t, wantResult, result)
}

func TestUnconstructedInputIsInvalidRatherThanOmitted(t *testing.T) {
	spec := validParameterSpec(domain.StringKind)
	spec.Default = stringValue(t, "fallback")
	p := parameter(t, spec)
	inputs := map[string]domain.Input{
		"input": {},
	}

	result, problems := domain.ResolveArguments([]domain.Parameter{
		p,
	}, inputs, domain.ArgumentContext{})

	assert.Empty(t, result)
	assert.Equal(t, []domain.ArgumentProblem{
		{
			Category:  domain.InvalidInputCategory,
			Parameter: "input",
			Field:     "input",
			Source:    domain.ExplicitSource,
		},
	}, problems)
}

func TestLiteralInputOwnsStringList(t *testing.T) {
	p := parameter(t, validParameterSpec(domain.StringListKind))
	items := []string{"original"}
	input := domain.LiteralInput(items)
	want := map[string]domain.ResolvedArgument{
		"input": {
			Value:  listValue(t, []string{"original"}),
			Source: domain.ExplicitSource,
		},
	}

	items[0] = "changed"
	result, problems := domain.ResolveArguments([]domain.Parameter{p}, map[string]domain.Input{
		"input": input,
	}, domain.ArgumentContext{})

	require.Empty(t, problems)
	assert.Equal(t, want, result)
}

func TestLiteralInputOwnsDecodedList(t *testing.T) {
	p := parameter(t, validParameterSpec(domain.StringListKind))
	items := []any{
		"original",
	}
	input := domain.LiteralInput(items)
	want := map[string]domain.ResolvedArgument{
		"input": {
			Value: listValue(t, []string{
				"original",
			}),
			Source: domain.ExplicitSource,
		},
	}

	items[0] = "changed"
	result, problems := domain.ResolveArguments([]domain.Parameter{
		p,
	}, map[string]domain.Input{
		"input": input,
	}, domain.ArgumentContext{})

	require.Empty(t, problems)
	assert.Equal(t, want, result)
}

func TestResolutionResultsAreIndependent(t *testing.T) {
	p := parameter(t, validParameterSpec(domain.StringListKind))
	inputs := map[string]domain.Input{
		"input": domain.LiteralInput([]string{
			"original",
		}),
	}
	first, firstProblems := domain.ResolveArguments([]domain.Parameter{
		p,
	}, inputs, domain.ArgumentContext{})
	require.Empty(t, firstProblems)
	items, ok := first["input"].Value.AsStringList()
	require.True(t, ok)
	want := map[string]domain.ResolvedArgument{
		"input": {
			Value: listValue(t, []string{
				"original",
			}),
			Source: domain.ExplicitSource,
		},
	}

	items[0] = "changed result"
	delete(first, "input")
	second, problems := domain.ResolveArguments([]domain.Parameter{
		p,
	}, inputs, domain.ArgumentContext{})

	require.Empty(t, problems)
	assert.Equal(t, want, second)
}

func TestTextDoublePreservesNegativeZero(t *testing.T) {
	p := parameter(t, validParameterSpec(domain.DoubleKind))

	result, problems := domain.ResolveArguments([]domain.Parameter{
		p,
	}, map[string]domain.Input{
		"input": domain.TextInput("-0.0"),
	}, domain.ArgumentContext{})

	require.Empty(t, problems)
	value, ok := result["input"].Value.AsDouble()
	require.True(t, ok)
	assert.True(t, math.Signbit(value))
}

func TestResolutionAcceptsNoParameters(t *testing.T) {
	result, problems := domain.ResolveArguments(nil, nil, domain.ArgumentContext{})

	assert.Empty(t, result)
	assert.Empty(t, problems)
}

func TestEmptyExpansionIsPresentForRequiredString(t *testing.T) {
	spec := validParameterSpec(domain.StringKind)
	spec.Required = true
	spec.Default = stringValue(t, "fallback")
	p := parameter(t, spec)
	argumentContext := domain.ArgumentContext{
		Environment: map[string]string{
			"EMPTY": "",
		},
	}
	want := map[string]domain.ResolvedArgument{
		"input": {
			Value:              stringValue(t, ""),
			Source:             domain.ExplicitSource,
			EnvironmentDerived: true,
		},
	}

	result, problems := domain.ResolveArguments([]domain.Parameter{
		p,
	}, map[string]domain.Input{
		"input": domain.TextInput("${EMPTY}"),
	}, argumentContext)

	require.Empty(t, problems)
	assert.Equal(t, want, result)
}

func TestNullAndAbsentProgrammaticValueNeverUseDefault(t *testing.T) {
	spec := validParameterSpec(domain.StringKind)
	spec.Default = stringValue(t, "fallback")
	p := parameter(t, spec)
	cases := []struct {
		name  string
		input domain.Input
	}{
		{
			"literal null",
			domain.LiteralInput(nil),
		},
		{
			"literal absent",
			domain.LiteralInput(domain.Value{}),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			result, problems := domain.ResolveArguments([]domain.Parameter{
				p,
			}, map[string]domain.Input{
				"input": tc.input,
			}, domain.ArgumentContext{})

			assert.Empty(t, result)
			assert.Equal(t, []domain.ArgumentProblem{
				{
					Category:  domain.InvalidValueCategory,
					Parameter: "input",
					Field:     "value",
					Source:    domain.ExplicitSource,
				},
			}, problems)
		})
	}
}

func TestListFallbackAndLiteralElementsDoNotExpand(t *testing.T) {
	spec := validParameterSpec(domain.StringListKind)
	spec.Environment = "BOUND"
	spec.Default = listValue(t, []string{
		"${DEFAULT}",
	})
	p := parameter(t, spec)
	cases := []struct {
		name            string
		inputs          map[string]domain.Input
		argumentContext domain.ArgumentContext
		want            domain.ResolvedArgument
	}{
		{
			"literal",
			map[string]domain.Input{
				"input": domain.LiteralInput([]string{
					"${UNSET}",
				}),
			},
			domain.ArgumentContext{},
			domain.ResolvedArgument{
				Value: listValue(t, []string{
					"${UNSET}",
				}),
				Source: domain.ExplicitSource,
			},
		},
		{
			"environment",
			nil,
			domain.ArgumentContext{
				Environment: map[string]string{
					"BOUND": `["${UNSET}"]`,
				},
			},
			domain.ResolvedArgument{
				Value: listValue(t, []string{
					"${UNSET}",
				}),
				Source:             domain.EnvironmentSource,
				EnvironmentDerived: true,
			},
		},
		{
			"default",
			nil,
			domain.ArgumentContext{},
			domain.ResolvedArgument{
				Value: listValue(t, []string{
					"${DEFAULT}",
				}),
				Source: domain.DefaultSource,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			result, problems := domain.ResolveArguments([]domain.Parameter{
				p,
			}, tc.inputs, tc.argumentContext)

			require.Empty(t, problems)
			assert.Equal(t, map[string]domain.ResolvedArgument{
				"input": tc.want,
			}, result)
		})
	}
}

func TestExpansionLeavesNonPlaceholderDollarTextLiteral(t *testing.T) {
	p := parameter(t, validParameterSpec(domain.StringKind))
	input := domain.TextInput("$NAME $$ $ ${OK} $$$${MISSING}")
	argumentContext := domain.ArgumentContext{
		Environment: map[string]string{
			"OK": "yes",
		},
	}
	want := map[string]domain.ResolvedArgument{
		"input": {
			Value:              stringValue(t, "$NAME $$ $ yes $$${MISSING}"),
			Source:             domain.ExplicitSource,
			EnvironmentDerived: true,
		},
	}

	result, problems := domain.ResolveArguments([]domain.Parameter{
		p,
	}, map[string]domain.Input{
		"input": input,
	}, argumentContext)

	require.Empty(t, problems)
	assert.Equal(t, want, result)
}

func TestArgumentProvenanceDistinguishesSubstitutionFromLiteralText(t *testing.T) {
	p := parameter(t, validParameterSpec(domain.StringKind))
	argumentContext := domain.ArgumentContext{
		Environment: map[string]string{
			"HOST":           "same",
			"ANDROID_SERIAL": "host",
		},
		TargetVariables: map[string]string{
			"ANDROID_SERIAL": "selected",
		},
	}
	cases := []struct {
		name               string
		input              domain.Input
		want               string
		environmentDerived bool
	}{
		{
			"host substitution",
			domain.TextInput("${HOST}"),
			"same",
			true,
		},
		{
			"selected target substitution",
			domain.TextInput("${ANDROID_SERIAL}"),
			"selected",
			true,
		},
		{
			"identical text without substitution",
			domain.TextInput("same"),
			"same",
			false,
		},
		{
			"escaped substitution",
			domain.TextInput("$${HOST}"),
			"${HOST}",
			false,
		},
		{
			"literal substitution syntax",
			domain.LiteralInput("${HOST}"),
			"${HOST}",
			false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := map[string]domain.ResolvedArgument{
				"input": {
					Value:              stringValue(t, tc.want),
					Source:             domain.ExplicitSource,
					EnvironmentDerived: tc.environmentDerived,
				},
			}

			resolved, problems := domain.ResolveArguments([]domain.Parameter{
				p,
			}, map[string]domain.Input{
				"input": tc.input,
			}, argumentContext)

			require.Empty(t, problems)
			assert.Equal(t, want, resolved)
		})
	}
}

func TestListArgumentProvenanceDistinguishesEscapesFromSubstitution(t *testing.T) {
	p := parameter(t, validParameterSpec(domain.StringListKind))
	argumentContext := domain.ArgumentContext{
		Environment: map[string]string{
			"HOST": "host",
		},
	}
	cases := []struct {
		name               string
		input              domain.Input
		want               []string
		environmentDerived bool
	}{
		{
			"text substitution",
			domain.TextInput(`["plain","${HOST}"]`),
			[]string{
				"plain",
				"host",
			},
			true,
		},
		{
			"text escape",
			domain.TextInput(`["plain","$${HOST}"]`),
			[]string{
				"plain",
				"${HOST}",
			},
			false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := map[string]domain.ResolvedArgument{
				"input": {
					Value:              listValue(t, tc.want),
					Source:             domain.ExplicitSource,
					EnvironmentDerived: tc.environmentDerived,
				},
			}

			resolved, problems := domain.ResolveArguments([]domain.Parameter{
				p,
			}, map[string]domain.Input{
				"input": tc.input,
			}, argumentContext)

			require.Empty(t, problems)
			assert.Equal(t, want, resolved)
		})
	}
}

func TestLiteralIntRejectsFloatingPointInputs(t *testing.T) {
	p := parameter(t, validParameterSpec(domain.IntKind))
	cases := []struct {
		name  string
		input float64
	}{
		{"integral float", 1},
		{"fraction", 1.5},
		{"below minimum", -2147483649},
		{"above maximum", 2147483648},
		{"positive infinity", math.Inf(1)},
		{"negative infinity", math.Inf(-1)},
		{"NaN", math.NaN()},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inputs := map[string]domain.Input{"input": domain.LiteralInput(tc.input)}

			resolved, problems := domain.ResolveArguments([]domain.Parameter{p}, inputs, domain.ArgumentContext{})

			assert.Empty(t, resolved)
			assert.Equal(t, []domain.ArgumentProblem{{
				Category:  domain.InvalidValueCategory,
				Parameter: "input",
				Field:     "value",
				Source:    domain.ExplicitSource,
			}}, problems)
		})
	}
}
