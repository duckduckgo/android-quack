package domain

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CapabilityKind distinguishes actions from recipes independently of parameter types.
type CapabilityKind string

const (
	// ActionKind identifies an action supplied by an app.
	ActionKind CapabilityKind = "action"
	// RecipeKind identifies a recipe definition without requiring an executor.
	RecipeKind CapabilityKind = "recipe"
)

// CapabilityID is a validated, comparable kind and exact name. CapabilityID{}
// is invalid. Names are literal, without qualifier semantics.
type CapabilityID struct {
	kind CapabilityKind
	name string
}

// Kind returns the identity's capability kind.
func (id CapabilityID) Kind() CapabilityKind {
	return id.kind
}

// Name returns the identity's exact name.
func (id CapabilityID) Name() string {
	return id.name
}

// NewCapabilityID validates a supported kind and a nonempty name without a leading
// '-'. Actions allow only ASCII letters, digits, underscores, dots, and hyphens.
// Recipes allow UTF-8 without whitespace or '='. It returns a CapabilityError on
// failure. Names are case-sensitive and are never trimmed or expanded.
func NewCapabilityID(kind CapabilityKind, name string) (CapabilityID, error) {
	id := CapabilityID{
		kind: kind,
		name: name,
	}
	if !validCapabilityKind(kind) {
		return CapabilityID{}, &CapabilityError{
			Code:  InvalidCapabilityID,
			Kind:  kind,
			Name:  name,
			Field: "kind",
		}
	}
	if !validCapabilityName(kind, name) {
		return CapabilityID{}, &CapabilityError{
			Code:  InvalidCapabilityID,
			Kind:  kind,
			Name:  name,
			Field: "name",
		}
	}
	return id, nil
}

// CapabilitySpec is an untrusted capability declaration passed to NewCapability.
type CapabilitySpec struct {
	// ID is a constructed action or recipe identity.
	ID CapabilityID
	// Description is optional UTF-8 text.
	Description string
	// Parameters contains validated parameters in declaration order.
	Parameters []Parameter
	// Source is a nonempty UTF-8 provenance label. It is opaque to the domain.
	Source string
}

// Capability holds an immutable definition. Capability{} is invalid
// and rejected by NewCatalog. A definition contains no execution implementation.
type Capability struct {
	spec  CapabilitySpec
	valid bool
}

// ID returns the capability's identity.
func (c Capability) ID() CapabilityID {
	return c.spec.ID
}

// Description returns the literal description.
func (c Capability) Description() string {
	return c.spec.Description
}

// Parameters returns a copy of the parameters in declaration order. The same
// definitions can supply presentation and ResolveArguments.
func (c Capability) Parameters() []Parameter {
	return slices.Clone(c.spec.Parameters)
}

// Source returns the opaque provenance label.
func (c Capability) Source() string {
	return c.spec.Source
}

// NewCapability validates a declaration and copies its parameter slice. The
// identity must be created by NewCapabilityID and each parameter by NewParameter.
// Invalid declarations and duplicate parameter names return a CapabilityError
// and Capability{}. An empty parameter list is valid.
// Callers must not mutate input slices concurrently with construction.
func NewCapability(spec CapabilitySpec) (Capability, error) {
	fail := func(code CapabilityErrorCode, field string, parameter string) (Capability, error) {
		return Capability{}, &CapabilityError{
			Code:      code,
			ID:        spec.ID,
			Field:     field,
			Parameter: parameter,
		}
	}
	if spec.ID == (CapabilityID{}) {
		return fail(InvalidCapabilityID, "id", "")
	}
	if !utf8.ValidString(spec.Description) {
		return fail(InvalidCapabilityDefinition, "description", "")
	}
	if spec.Source == "" || !utf8.ValidString(spec.Source) {
		return fail(InvalidCapabilityDefinition, "source", "")
	}
	seen := make(map[string]bool, len(spec.Parameters))
	for _, parameter := range spec.Parameters {
		if !parameter.valid {
			return fail(InvalidCapabilityParameter, "parameters", "")
		}
		if spec.ID.Kind() == ActionKind && (parameter.Kind() == NumberKind || parameter.Kind() == BigIntKind) {
			return fail(InvalidCapabilityParameter, "parameters", parameter.Name())
		}
		if seen[parameter.Name()] {
			return fail(DuplicateCapabilityParameter, "parameters", parameter.Name())
		}
		seen[parameter.Name()] = true
	}
	spec.Parameters = slices.Clone(spec.Parameters)
	return Capability{
		spec:  spec,
		valid: true,
	}, nil
}

// CapabilityErrorCode identifies a failed identity or definition rule.
type CapabilityErrorCode string

const (
	// InvalidCapabilityID reports an unsupported kind, invalid name, or CapabilityID{}.
	InvalidCapabilityID CapabilityErrorCode = "invalid_capability_id"
	// InvalidCapabilityDefinition reports invalid description or source text.
	InvalidCapabilityDefinition CapabilityErrorCode = "invalid_capability_definition"
	// InvalidCapabilityParameter reports an invalid parameter or a recipe-only kind on an action.
	InvalidCapabilityParameter CapabilityErrorCode = "invalid_capability_parameter"
	// DuplicateCapabilityParameter reports repeated parameter names in a definition.
	DuplicateCapabilityParameter CapabilityErrorCode = "duplicate_capability_parameter"
)

// CapabilityError identifies a rejected declaration without retaining argument
// values. ID identifies the declaration, Field the failed field, and Parameter
// a duplicate parameter name when available.
type CapabilityError struct {
	Code CapabilityErrorCode
	// Name and Kind preserve rejected identity input without exposing an invalid ID.
	Name      string
	Kind      CapabilityKind
	ID        CapabilityID
	Field     string
	Parameter string
}

// Error describes a failed identity or definition rule.
func (e *CapabilityError) Error() string {
	kind, name := e.ID.Kind(), e.ID.Name()
	if e.Field == "kind" || e.Field == "name" {
		kind, name = e.Kind, e.Name
	}
	return fmt.Sprintf("%s: capability %s %q: %s parameter %q", e.Code, kind, name, e.Field, e.Parameter)
}

func validCapabilityKind(kind CapabilityKind) bool {
	return kind == ActionKind || kind == RecipeKind
}

func validCapabilityName(kind CapabilityKind, name string) bool {
	if kind == ActionKind {
		if name == "" || strings.HasPrefix(name, "-") {
			return false
		}
		for _, c := range name {
			if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '.' || c == '-' {
				continue
			}
			return false
		}
		return true
	}
	return name != "" && utf8.ValidString(name) && !strings.HasPrefix(name, "-") && !strings.ContainsRune(name, '=') &&
		!strings.ContainsFunc(name, unicode.IsSpace)
}
