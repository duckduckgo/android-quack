package domain_test

import (
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParameterPreservesMetadataAndDefault(t *testing.T) {
	spec := domain.ParameterSpec{
		Name:        "greeting",
		Description: "Literal UTF-8 greeting. café",
		Kind:        domain.StringKind,
		Required:    true,
		Default:     stringValue(t, "${GREETING}"),
		Hints: []string{
			"hello",
			"hi",
		},
		Environment: "APP_GREETING",
	}

	p, err := domain.NewParameter(spec)

	require.NoError(t, err)
	assert.Equal(t, "greeting", p.Name())
	assert.Equal(t, "Literal UTF-8 greeting. café", p.Description())
	assert.Equal(t, domain.StringKind, p.Kind())
	assert.True(t, p.Required())
	assert.Equal(t, "APP_GREETING", p.Environment())
	got, ok := p.Default().AsString()
	require.True(t, ok)
	assert.Equal(t, "${GREETING}", got)
	assert.Equal(t, []string{
		"hello",
		"hi",
	}, p.Hints())
}

func TestParameterAcceptsNamesUsedByExistingDeclarations(t *testing.T) {
	inputs := []string{
		"title",
		"user-name",
		"user.name",
		"9lives",
		"café",
		"_name",
		"name-",
	}

	for _, name := range inputs {
		t.Run(name, func(t *testing.T) {
			spec := domain.ParameterSpec{
				Name: name,
				Kind: domain.StringKind,
			}

			p, err := domain.NewParameter(spec)

			require.NoError(t, err)
			assert.Equal(t, name, p.Name())
		})
	}
}

func TestParameterRejectsNamesThatCannotBeArgumentNames(t *testing.T) {
	inputs := []string{
		"",
		"-name",
		"name=value",
		"two words",
		"name\t",
		"name\n",
		"name\u00a0",
		"\xff",
	}

	for _, name := range inputs {
		t.Run(name, func(t *testing.T) {
			spec := domain.ParameterSpec{
				Name: name,
				Kind: domain.StringKind,
			}

			_, err := domain.NewParameter(spec)

			assertValidationError(t, err, domain.InvalidDefinitionCategory, name, "name")
		})
	}
}

func TestParameterAcceptsASCIIEnvironmentIdentifiers(t *testing.T) {
	inputs := []string{
		"",
		"APP_TOKEN",
		"_TOKEN2",
		"token",
	}

	for _, binding := range inputs {
		t.Run(binding, func(t *testing.T) {
			spec := domain.ParameterSpec{
				Name:        "token",
				Kind:        domain.StringKind,
				Environment: binding,
			}

			p, err := domain.NewParameter(spec)

			require.NoError(t, err)
			assert.Equal(t, binding, p.Environment())
		})
	}
}

func TestParameterRejectsInvalidEnvironmentBindings(t *testing.T) {
	inputs := []string{
		"9TOKEN",
		"APP-TOKEN",
		"APP.TOKEN",
		"APP TOKEN",
		"café",
		"APP=TOKEN",
		"\xff",
	}

	for _, binding := range inputs {
		t.Run(binding, func(t *testing.T) {
			spec := domain.ParameterSpec{
				Name:        "token",
				Kind:        domain.StringKind,
				Environment: binding,
			}

			_, err := domain.NewParameter(spec)

			assertValidationError(t, err, domain.InvalidDefinitionCategory, "token", "environment")
		})
	}
}

func TestParameterRejectsUnsupportedKinds(t *testing.T) {
	inputs := []domain.Kind{
		"",
		"json",
		"integer",
	}

	for _, kind := range inputs {
		t.Run(string(kind), func(t *testing.T) {
			spec := validParameterSpec(domain.StringKind)
			spec.Kind = kind

			_, err := domain.NewParameter(spec)

			assertValidationError(t, err, domain.InvalidDefinitionCategory, "input", "kind")
		})
	}
}

func TestParameterRejectsInvalidUTF8Description(t *testing.T) {
	spec := validParameterSpec(domain.StringKind)
	spec.Description = "\xff"
	value := stringValue(t, "valid")

	p, err := domain.NewParameter(spec)
	validationErr := p.Validate(value)

	assertValidationError(t, err, domain.InvalidDefinitionCategory, "input", "description")
	assertValidationError(t, validationErr, domain.InvalidParameterCategory, "", "parameter")
}

func TestEnumRequiresChoices(t *testing.T) {
	spec := domain.ParameterSpec{
		Name: "mode",
		Kind: domain.EnumKind,
	}

	_, err := domain.NewParameter(spec)

	assertValidationError(t, err, domain.InvalidDefinitionCategory, "mode", "choices")
}

func TestEnumRejectsDuplicateChoices(t *testing.T) {
	spec := domain.ParameterSpec{
		Name: "mode",
		Kind: domain.EnumKind,
		Choices: []string{
			"fast",
			"fast",
		},
	}

	_, err := domain.NewParameter(spec)

	assertValidationError(t, err, domain.InvalidDefinitionCategory, "mode", "choices")
}

func TestEnumRejectsChoicesEqualIgnoringCase(t *testing.T) {
	choices := [][]string{{"fast", "FAST"}, {"é", "É"}, {"I", "ı"}, {"I", "İ"}}
	for _, values := range choices {
		t.Run(values[0], func(t *testing.T) {
			spec := domain.ParameterSpec{Name: "mode", Kind: domain.EnumKind, Choices: values}

			_, err := domain.NewParameter(spec)

			assertValidationError(t, err, domain.InvalidDefinitionCategory, "mode", "choices")
		})
	}
}

func TestEnumPreservesChoiceAndDefaultSpelling(t *testing.T) {
	spec := domain.ParameterSpec{
		Name: "mode", Kind: domain.EnumKind,
		Choices: []string{"Fast", "slow"}, Default: stringValue(t, "FAST"),
	}

	p, err := domain.NewParameter(spec)

	require.NoError(t, err)
	assert.Equal(t, []string{"Fast", "slow"}, p.Choices())
	assert.Equal(t, stringValue(t, "FAST"), p.Default())
}

func TestEnumRejectsInvalidUTF8Choice(t *testing.T) {
	spec := domain.ParameterSpec{
		Name: "mode",
		Kind: domain.EnumKind,
		Choices: []string{
			"\xff",
		},
	}

	_, err := domain.NewParameter(spec)

	assertValidationError(t, err, domain.InvalidDefinitionCategory, "mode", "choices")
}

func TestNonEnumRejectsChoices(t *testing.T) {
	spec := validParameterSpec(domain.StringKind)
	spec.Choices = []string{
		"fast",
	}

	_, err := domain.NewParameter(spec)

	assertValidationError(t, err, domain.InvalidDefinitionCategory, "input", "choices")
}

func TestEnumChoicesMatchIgnoringCase(t *testing.T) {
	p := parameter(t, domain.ParameterSpec{
		Name: "mode",
		Kind: domain.EnumKind,
		Choices: []string{
			"Fast",
			"é",
			"",
		},
	})
	inputs := []string{
		"fast",
		"FAST",
		"Fast",
		"É",
		"é",
		"",
	}

	for _, text := range inputs {
		t.Run(text, func(t *testing.T) {
			value := stringValue(t, text)

			err := p.Validate(value)

			require.NoError(t, err)
		})
	}
}

func TestEnumRejectsStringsOutsideChoices(t *testing.T) {
	p := parameter(t, domain.ParameterSpec{
		Name: "mode",
		Kind: domain.EnumKind,
		Choices: []string{
			"fast",
			"é",
		},
	})
	inputs := []string{
		"slow",
		" fast",
		"fast ",
		"e\u0301",
		"",
	}

	for _, text := range inputs {
		t.Run(text, func(t *testing.T) {
			value := stringValue(t, text)

			err := p.Validate(value)

			assertValidationError(t, err, domain.InvalidValueCategory, "mode", "value")
		})
	}
}

func TestRequiredRejectsAbsenceEvenWithDefault(t *testing.T) {
	p := parameter(t, domain.ParameterSpec{
		Name:     "title",
		Kind:     domain.StringKind,
		Required: true,
		Default:  stringValue(t, "default"),
	})
	value := domain.Value{}

	err := p.Validate(value)

	assertValidationError(t, err, domain.MissingValueCategory, "title", "value")
}

func TestRequiredCanBeDeclaredWithoutDefault(t *testing.T) {
	spec := domain.ParameterSpec{
		Name:     "title",
		Kind:     domain.StringKind,
		Required: true,
	}

	p, err := domain.NewParameter(spec)

	require.NoError(t, err)
	assert.False(t, p.Default().Present())
}

func TestOptionalAcceptsAbsence(t *testing.T) {
	p := parameter(t, domain.ParameterSpec{
		Name: "title",
		Kind: domain.StringKind,
	})
	value := domain.Value{}

	err := p.Validate(value)

	require.NoError(t, err)
}

func TestRequiredAcceptsExplicitEmptyString(t *testing.T) {
	p := parameter(t, domain.ParameterSpec{
		Name:     "title",
		Kind:     domain.StringKind,
		Required: true,
	})
	value := stringValue(t, "")

	err := p.Validate(value)

	require.NoError(t, err)
}

func TestRequiredAcceptsExplicitEmptyList(t *testing.T) {
	p := parameter(t, domain.ParameterSpec{
		Name:     "tags",
		Kind:     domain.StringListKind,
		Required: true,
	})
	value := listValue(t, []string{})

	err := p.Validate(value)

	require.NoError(t, err)
}

func TestRequiredAcceptsListContainingEmptyString(t *testing.T) {
	p := parameter(t, domain.ParameterSpec{
		Name:     "tags",
		Kind:     domain.StringListKind,
		Required: true,
	})
	value := listValue(t, []string{
		"",
	})

	err := p.Validate(value)

	require.NoError(t, err)
}

func TestHintsDoNotRestrictStringValues(t *testing.T) {
	p := parameter(t, domain.ParameterSpec{
		Name: "title",
		Kind: domain.StringKind,
		Hints: []string{
			"suggested",
		},
	})
	value := stringValue(t, "other")

	err := p.Validate(value)

	require.NoError(t, err)
}

func TestHintsDoNotRestrictListItems(t *testing.T) {
	p := parameter(t, domain.ParameterSpec{
		Name: "tags",
		Kind: domain.StringListKind,
		Hints: []string{
			"suggested",
		},
	})
	value := listValue(t, []string{
		"other",
		"",
	})

	err := p.Validate(value)

	require.NoError(t, err)
}

func TestParameterRejectsHintsOnOtherKinds(t *testing.T) {
	inputs := []domain.Kind{
		domain.IntKind,
		domain.LongKind,
		domain.DoubleKind,
		domain.BoolKind,
		domain.EnumKind,
	}

	for _, kind := range inputs {
		t.Run(string(kind), func(t *testing.T) {
			spec := validParameterSpec(kind)
			spec.Hints = []string{
				"suggested",
			}

			_, err := domain.NewParameter(spec)

			assertValidationError(t, err, domain.InvalidDefinitionCategory, "input", "hints")
		})
	}
}

func TestParameterRejectsInvalidUTF8Hint(t *testing.T) {
	spec := domain.ParameterSpec{
		Name: "title",
		Kind: domain.StringKind,
		Hints: []string{
			"\xff",
		},
	}

	_, err := domain.NewParameter(spec)

	assertValidationError(t, err, domain.InvalidDefinitionCategory, "title", "hints")
}

func TestDefaultMustMatchParameterType(t *testing.T) {
	spec := domain.ParameterSpec{
		Name:    "title",
		Kind:    domain.StringKind,
		Default: longValue(t, 42),
	}

	_, err := domain.NewParameter(spec)

	assertValidationError(t, err, domain.InvalidDefinitionCategory, "title", "default")
}

func TestEnumDefaultMustMatchChoice(t *testing.T) {
	spec := domain.ParameterSpec{
		Name: "mode",
		Kind: domain.EnumKind,
		Choices: []string{
			"fast",
		},
		Default: stringValue(t, "slow"),
	}

	_, err := domain.NewParameter(spec)

	assertValidationError(t, err, domain.InvalidDefinitionCategory, "mode", "default")
}

func TestEnumAcceptsEmptyDefaultWhenDeclaredChoice(t *testing.T) {
	spec := domain.ParameterSpec{
		Name: "mode",
		Kind: domain.EnumKind,
		Choices: []string{
			"",
		},
		Required: true,
		Default:  stringValue(t, ""),
	}

	p, err := domain.NewParameter(spec)

	require.NoError(t, err)
	got, ok := p.Default().AsString()
	require.True(t, ok)
	assert.True(t, p.Default().Present())
	assert.Equal(t, "", got)
}

func TestUnconstructedParameterRejectsAbsentValue(t *testing.T) {
	var p domain.Parameter
	value := domain.Value{}

	err := p.Validate(value)

	assertValidationError(t, err, domain.InvalidParameterCategory, "", "parameter")
}

func TestUnconstructedParameterRejectsPresentValue(t *testing.T) {
	var p domain.Parameter
	value := stringValue(t, "title")

	err := p.Validate(value)

	assertValidationError(t, err, domain.InvalidParameterCategory, "", "parameter")
}

func TestChoicesCopiesConstructorInput(t *testing.T) {
	choices := []string{
		"fast",
		"slow",
	}
	p := parameter(t, domain.ParameterSpec{
		Name:    "mode",
		Kind:    domain.EnumKind,
		Choices: choices,
	})
	original := stringValue(t, "fast")
	changed := stringValue(t, "changed")

	choices[0] = "changed"

	originalErr := p.Validate(original)
	changedErr := p.Validate(changed)
	assert.Equal(t, []string{
		"fast",
		"slow",
	}, p.Choices())
	require.NoError(t, originalErr)
	assertValidationError(t, changedErr, domain.InvalidValueCategory, "mode", "value")
}

func TestChoicesCopiesGetterOutput(t *testing.T) {
	p := parameter(t, domain.ParameterSpec{
		Name: "mode",
		Kind: domain.EnumKind,
		Choices: []string{
			"fast",
			"slow",
		},
	})
	output := p.Choices()
	original := stringValue(t, "fast")
	changed := stringValue(t, "changed")

	output[0] = "changed"

	originalErr := p.Validate(original)
	changedErr := p.Validate(changed)
	assert.Equal(t, []string{
		"fast",
		"slow",
	}, p.Choices())
	require.NoError(t, originalErr)
	assertValidationError(t, changedErr, domain.InvalidValueCategory, "mode", "value")
}

func TestHintsCopiesConstructorInput(t *testing.T) {
	hints := []string{
		"first",
		"second",
	}
	p := parameter(t, domain.ParameterSpec{
		Name:  "title",
		Kind:  domain.StringKind,
		Hints: hints,
	})

	hints[0] = "changed"

	assert.Equal(t, []string{
		"first",
		"second",
	}, p.Hints())
}

func TestHintsCopiesGetterOutput(t *testing.T) {
	p := parameter(t, domain.ParameterSpec{
		Name: "title",
		Kind: domain.StringKind,
		Hints: []string{
			"first",
			"second",
		},
	})
	output := p.Hints()

	output[0] = "changed"

	assert.Equal(t, []string{
		"first",
		"second",
	}, p.Hints())
}

func TestDefaultListCannotBeMutatedThroughGetter(t *testing.T) {
	p := parameter(t, domain.ParameterSpec{
		Name: "tags",
		Kind: domain.StringListKind,
		Default: listValue(t, []string{
			"original",
		}),
	})
	output, ok := p.Default().AsStringList()
	require.True(t, ok)

	output[0] = ""

	got, ok := p.Default().AsStringList()
	require.True(t, ok)
	assert.Equal(t, []string{
		"original",
	}, got)
	value := p.Default()
	err := p.Validate(value)
	require.NoError(t, err)
}

func TestParameterDoesNotRetainMutableDeclaration(t *testing.T) {
	spec := domain.ParameterSpec{
		Name:        "title",
		Kind:        domain.StringKind,
		Required:    true,
		Default:     stringValue(t, "original"),
		Environment: "APP_TITLE",
	}
	p := parameter(t, spec)

	spec.Name = "changed"
	spec.Kind = domain.LongKind
	spec.Required = false
	spec.Default = longValue(t, 42)
	spec.Environment = "CHANGED"

	assert.Equal(t, "title", p.Name())
	assert.Equal(t, domain.StringKind, p.Kind())
	assert.True(t, p.Required())
	assert.Equal(t, "APP_TITLE", p.Environment())
	got, ok := p.Default().AsString()
	require.True(t, ok)
	assert.Equal(t, "original", got)
	value := domain.Value{}
	validationErr := p.Validate(value)
	assertValidationError(t, validationErr, domain.MissingValueCategory, "title", "value")
}

func TestValueErrorsDoNotEchoSecretContent(t *testing.T) {
	const secret = "secret-token-123"
	p := parameter(t, domain.ParameterSpec{
		Name: "token",
		Kind: domain.EnumKind,
		Choices: []string{
			"allowed",
		},
	})
	value := stringValue(t, secret)

	err := p.Validate(value)

	assertValidationError(t, err, domain.InvalidValueCategory, "token", "value")
	assert.NotContains(t, err.Error(), secret)
}

func TestDefaultErrorsDoNotEchoSecretContent(t *testing.T) {
	const secret = "secret-token-123"
	spec := domain.ParameterSpec{
		Name: "token",
		Kind: domain.EnumKind,
		Choices: []string{
			"allowed",
		},
		Default: stringValue(t, secret),
	}

	_, err := domain.NewParameter(spec)

	assertValidationError(t, err, domain.InvalidDefinitionCategory, "token", "default")
	assert.NotContains(t, err.Error(), secret)
}

func TestParameterAcceptsDeclaredValueTypes(t *testing.T) {
	scenarios := []struct {
		kind  domain.Kind
		value domain.Value
	}{
		{
			domain.StringKind,
			stringValue(t, "literal"),
		},
		{
			domain.IntKind,
			intValue(t, 42),
		},
		{
			domain.LongKind,
			longValue(t, 9223372036854775807),
		},
		{
			domain.DoubleKind,
			doubleValue(t, 0.5),
		},
		{
			domain.BoolKind,
			boolValue(t, false),
		},
		{
			domain.StringListKind,
			listValue(t, []string{
				"one",
				"two",
			}),
		},
	}

	for _, scenario := range scenarios {
		t.Run(string(scenario.kind), func(t *testing.T) {
			p := parameter(t, domain.ParameterSpec{
				Name:     "input",
				Kind:     scenario.kind,
				Required: true,
				Default:  scenario.value,
			})
			value := scenario.value

			err := p.Validate(value)

			require.NoError(t, err)
			assert.Equal(t, scenario.value, p.Default())
		})
	}
}

func TestParameterRejectsOtherValueTypesWithoutCoercion(t *testing.T) {
	scenarios := []struct {
		kind  domain.Kind
		value domain.Value
	}{
		{
			domain.StringKind,
			boolValue(t, false),
		},
		{
			domain.IntKind,
			longValue(t, 42),
		},
		{
			domain.LongKind,
			intValue(t, 42),
		},
		{
			domain.DoubleKind,
			longValue(t, 42),
		},
		{
			domain.BoolKind,
			stringValue(t, "false"),
		},
		{
			domain.StringListKind,
			stringValue(t, "[]"),
		},
		{
			domain.EnumKind,
			listValue(t, []string{
				"choice",
			}),
		},
	}

	for _, scenario := range scenarios {
		t.Run(string(scenario.kind), func(t *testing.T) {
			spec := validParameterSpec(scenario.kind)
			p := parameter(t, spec)
			value := scenario.value

			validationErr := p.Validate(value)

			assertValidationError(t, validationErr, domain.InvalidValueCategory, "input", "value")
		})
	}
}
