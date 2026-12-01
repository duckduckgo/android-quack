package domain

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ParameterSpec is an untrusted parameter declaration passed to NewParameter.
// Its strings are literal. No environment lookup or expansion occurs.
type ParameterSpec struct {
	// Name is nonempty UTF-8 without whitespace or '=', and cannot start '-'.
	Name string
	// Description is optional UTF-8 text.
	Description string
	// Kind selects the accepted value type.
	Kind Kind
	// Required rejects absence, independently of empty content.
	Required bool
	// Default is absent or a present value satisfying the parameter's rules.
	Default Value
	// Choices contains strings unique ignoring case for an enum, including empty strings.
	// Enums require at least one choice; other kinds reject choices.
	Choices []string
	// Hints suggests string or list content without restricting accepted values.
	Hints []string
	// Environment is an optional binding matching [A-Za-z_][A-Za-z0-9_]*.
	Environment string
}

// Parameter holds a validated, immutable definition. Parameter{} is invalid.
// Validate rejects it even when the supplied value is absent.
type Parameter struct {
	spec  ParameterSpec
	valid bool
}

// Name returns the parameter's identifier.
func (p Parameter) Name() string {
	return p.spec.Name
}

// Description returns the literal description.
func (p Parameter) Description() string {
	return p.spec.Description
}

// Kind returns the declared parameter type.
func (p Parameter) Kind() Kind {
	return p.spec.Kind
}

// Required reports whether absence is rejected.
func (p Parameter) Required() bool {
	return p.spec.Required
}

// Default returns the declared default, or an absent value if none was declared.
func (p Parameter) Default() Value {
	return p.spec.Default
}

// Choices returns a copy of the enum choices in declaration order.
func (p Parameter) Choices() []string {
	return slices.Clone(p.spec.Choices)
}

// Hints returns a copy of the suggestions in declaration order.
func (p Parameter) Hints() []string {
	return slices.Clone(p.spec.Hints)
}

// Environment returns the binding name without reading its value.
func (p Parameter) Environment() string {
	return p.spec.Environment
}

// Validate checks presence, type, and enum membership without resolving defaults or
// environment bindings. Optional absence succeeds; required absence returns a
// MissingValueCategory error. Type and enum membership failures return an
// InvalidValueCategory error. Enum membership ignores case and preserves the supplied
// spelling. Parameter{} returns InvalidParameterCategory.
func (p Parameter) Validate(value Value) error {
	if !p.valid {
		return &ValidationError{
			Category: InvalidParameterCategory,
			Field:    "parameter",
			message:  "must be constructed with NewParameter",
		}
	}
	fail := func(message string) error {
		return &ValidationError{
			Category:  InvalidValueCategory,
			Parameter: p.spec.Name,
			Field:     "value",
			message:   message,
		}
	}
	if !value.Present() {
		if p.spec.Required {
			return &ValidationError{
				Category:  MissingValueCategory,
				Parameter: p.spec.Name,
				Field:     "value",
				message:   "is required",
			}
		}
		return nil
	}
	want := p.spec.Kind
	if want == EnumKind {
		want = StringKind
	}
	if value.kind != want {
		return fail("must match the parameter type")
	}
	if p.spec.Kind == EnumKind && !containsChoice(p.spec.Choices, value.text) {
		return fail("must match an enum choice ignoring case")
	}
	return nil
}

// NewParameter validates a declaration and copies its collections. Invalid
// declarations, choices, hints, or defaults return an InvalidDefinitionCategory
// error identifying the parameter and field.
//
// Callers must not mutate input collections concurrently with construction.
func NewParameter(spec ParameterSpec) (Parameter, error) {
	fail := func(field string, message string) (Parameter, error) {
		return Parameter{}, &ValidationError{
			Category:  InvalidDefinitionCategory,
			Parameter: spec.Name,
			Field:     field,
			message:   message,
		}
	}
	if spec.Name == "" || !utf8.ValidString(spec.Name) || strings.HasPrefix(spec.Name, "-") || strings.ContainsRune(spec.Name, '=') ||
		strings.ContainsFunc(spec.Name, unicode.IsSpace) {
		return fail("name", "must be nonempty UTF-8 without whitespace or '=', and cannot start '-'")
	}
	if !utf8.ValidString(spec.Description) {
		return fail("description", "must be valid UTF-8")
	}
	switch spec.Kind {
	case StringKind, IntKind, LongKind, DoubleKind, NumberKind, BigIntKind, BoolKind, StringListKind, EnumKind:
	default:
		return fail("kind", "must identify a supported parameter type")
	}
	if spec.Environment != "" && !identifier(spec.Environment) {
		return fail("environment", "must be an ASCII identifier")
	}
	if spec.Kind == EnumKind {
		if len(spec.Choices) == 0 {
			return fail("choices", "must contain at least one enum choice")
		}
		for i, choice := range spec.Choices {
			if !utf8.ValidString(choice) {
				return fail("choices", "must contain valid UTF-8")
			}
			if containsChoice(spec.Choices[:i], choice) {
				return fail("choices", "must contain unique strings ignoring case")
			}
		}
	} else if len(spec.Choices) != 0 {
		return fail("choices", "applies only to enums")
	}
	if len(spec.Hints) != 0 && spec.Kind != StringKind && spec.Kind != StringListKind {
		return fail("hints", "applies only to strings and string lists")
	}
	for _, hint := range spec.Hints {
		if !utf8.ValidString(hint) {
			return fail("hints", "must contain valid UTF-8")
		}
	}
	spec.Choices = slices.Clone(spec.Choices)
	spec.Hints = slices.Clone(spec.Hints)
	p := Parameter{
		spec:  spec,
		valid: true,
	}
	if spec.Default.Present() {
		if err := p.Validate(spec.Default); err != nil {
			return fail("default", "must satisfy the parameter's type and choices")
		}
	}
	return p, nil
}

func identifier(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_' || (i > 0 && c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}

func containsChoice(choices []string, value string) bool {
	return slices.ContainsFunc(choices, func(choice string) bool {
		return EnumChoicesEqual(choice, value)
	})
}

// EnumChoicesEqual compares enum values using the same locale-independent rule as
// Android: uppercase then lowercase each Unicode code point. It does not normalize
// Unicode or expand a code point into several characters.
func EnumChoicesEqual(left string, right string) bool {
	return enumCaseKey(left) == enumCaseKey(right)
}

func enumCaseKey(value string) string {
	return strings.Map(func(r rune) rune {
		return unicode.ToLower(unicode.ToUpper(r))
	}, value)
}
