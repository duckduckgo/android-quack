package domain

import "fmt"

// ErrorCategory identifies the kind of domain validation failure.
type ErrorCategory string

const (
	// MalformedArgumentCategory identifies invalid name=value syntax.
	MalformedArgumentCategory ErrorCategory = "malformed_argument"
	// DuplicateArgumentCategory identifies repeated text argument names.
	DuplicateArgumentCategory ErrorCategory = "duplicate_argument"
	// UnknownArgumentCategory identifies undeclared argument names.
	UnknownArgumentCategory ErrorCategory = "unknown_argument"
	// DuplicateParameterCategory identifies repeated parameter definitions.
	DuplicateParameterCategory ErrorCategory = "duplicate_parameter"
	// InvalidInputCategory identifies an unconstructed input.
	InvalidInputCategory ErrorCategory = "invalid_input"
	// InvalidExpansionCategory identifies malformed variable reference syntax.
	InvalidExpansionCategory ErrorCategory = "invalid_expansion"
	// UnsetVariableCategory identifies an unavailable expansion variable.
	UnsetVariableCategory ErrorCategory = "unset_variable"
	// InvalidDefinitionCategory identifies a rejected parameter declaration.
	InvalidDefinitionCategory ErrorCategory = "invalid_definition"
	// InvalidValueCategory identifies an invalid value or a parameter mismatch.
	InvalidValueCategory ErrorCategory = "invalid_value"
	// MissingValueCategory identifies absence for a required parameter.
	MissingValueCategory ErrorCategory = "missing_value"
	// InvalidParameterCategory identifies use of an unconstructed parameter.
	InvalidParameterCategory ErrorCategory = "invalid_parameter"
)

// ValidationError identifies a rejected field without retaining its value.
// Parameter is empty for standalone value construction and Parameter{} validation.
// Field identifies the declaration field or "value" for a supplied value.
type ValidationError struct {
	Category  ErrorCategory
	Parameter string
	Field     string
	message   string
}

// Error describes the rule that failed without including supplied values.
func (e *ValidationError) Error() string {
	if e.Parameter == "" {
		return fmt.Sprintf("%s: %s %s", e.Category, e.Field, e.message)
	}
	return fmt.Sprintf("%s: parameter %q: %s %s", e.Category, e.Parameter, e.Field, e.message)
}

func valueError(field string, message string) *ValidationError {
	return &ValidationError{
		Category: InvalidValueCategory,
		Field:    field,
		message:  message,
	}
}
