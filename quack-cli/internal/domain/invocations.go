package domain

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

// Invocation requests a capability by name. An empty Kind requests unqualified
// lookup. Empty device and package filters select the sole matching target.
// Inputs may be incomplete or invalid.
type Invocation struct {
	Serial  string
	Package string
	Name    string
	Kind    CapabilityKind
	Inputs  map[string]Input
}

// PreparedInvocation binds a capability and resolved arguments to its selected
// target. Construct values with NewPreparedInvocation. The zero value is invalid.
type PreparedInvocation struct {
	target     Target
	capability Capability
	arguments  map[string]ResolvedArgument
}

// Target returns the device and app bound to this invocation.
func (p PreparedInvocation) Target() Target {
	return p.target
}

// Capability returns the capability definition bound to this invocation.
func (p PreparedInvocation) Capability() Capability {
	return p.capability
}

// Arguments returns an independent map including absent values and provenance.
func (p PreparedInvocation) Arguments() map[string]ResolvedArgument {
	return maps.Clone(p.arguments)
}

// EnvironmentStrings returns the string and string list contents of environment-derived
// arguments, ordered by parameter name.
func (p PreparedInvocation) EnvironmentStrings() []string {
	var values []string
	for _, name := range slices.Sorted(maps.Keys(p.arguments)) {
		argument := p.arguments[name]
		if !argument.EnvironmentDerived {
			continue
		}
		if value, ok := argument.Value.AsString(); ok {
			values = append(values, value)
		}
		if list, ok := argument.Value.AsStringList(); ok {
			values = append(values, list...)
		}
	}
	return values
}

// Valid reports whether preparation succeeded. The zero value is invalid.
func (p PreparedInvocation) Valid() bool {
	return p.arguments != nil
}

// NewPreparedInvocation validates a target and constructed capability, then resolves
// inputs using the supplied argument context. Target identities must be nonempty
// UTF-8; adapters own platform syntax. Argument problems return
// an ArgumentError. Invalid targets or capabilities return a ValidationError.
// Failure returns the zero invocation. Input collections must not change during
// construction; successful values and their accessors own independent collections.
func NewPreparedInvocation(
	target Target,
	capability Capability,
	inputs map[string]Input,
	argumentContext ArgumentContext,
) (PreparedInvocation, error) {
	for _, identity := range []struct {
		field string
		value string
	}{
		{
			"target.serial",
			target.Serial,
		},
		{
			"target.package",
			target.Package,
		},
	} {
		if identity.value == "" || !utf8.ValidString(identity.value) {
			return PreparedInvocation{}, valueError(identity.field, "must be nonempty UTF-8")
		}
	}
	if !capability.valid {
		return PreparedInvocation{}, valueError("capability", "must be a constructed capability")
	}
	resolved, problems := ResolveArguments(capability.Parameters(), inputs, argumentContext)
	if len(problems) != 0 {
		return PreparedInvocation{}, &ArgumentError{
			Target:     target,
			Capability: capability.ID(),
			Problems:   problems,
		}
	}
	return PreparedInvocation{
		target:     target,
		capability: capability,
		arguments:  resolved,
	}, nil
}

// ArgumentError identifies the capability and all argument problems that prevented preparation.
type ArgumentError struct {
	Target     Target
	Capability CapabilityID
	Problems   []ArgumentProblem
}

// Error describes the capability and each affected field without printing argument values.
func (e *ArgumentError) Error() string {
	var message strings.Builder
	fmt.Fprintf(&message, "device %q app %q %s %q", e.Target.Serial, e.Target.Package, e.Capability.Kind(), e.Capability.Name())
	for _, p := range e.Problems {
		fmt.Fprintf(&message, "\n  %s", p)
	}
	return message.String()
}
