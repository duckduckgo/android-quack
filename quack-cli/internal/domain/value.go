// Package domain defines Quack values, validates declarations, and resolves
// targets, capabilities, and arguments from supplied facts. It performs no I/O.
package domain

import (
	"math"
	"math/big"
	"slices"
	"unicode/utf8"
)

// Kind identifies a parameter's declared type or a present value's type.
// The empty kind identifies an absent value and is not a valid parameter kind.
type Kind string

const (
	// StringKind accepts literal UTF-8 strings.
	StringKind Kind = "string"
	// IntKind accepts signed 32-bit integers.
	IntKind Kind = "int"
	// LongKind accepts signed 64-bit integers.
	LongKind Kind = "long"
	// DoubleKind accepts finite binary floating-point numbers.
	DoubleKind Kind = "double"
	// NumberKind accepts finite recipe numbers.
	NumberKind Kind = "number"
	// BigIntKind accepts arbitrary precision recipe integers.
	BigIntKind Kind = "bigint"
	// BoolKind accepts booleans.
	BoolKind Kind = "bool"
	// StringListKind accepts ordered lists of literal UTF-8 strings.
	StringListKind Kind = "string_list"
	// EnumKind accepts string values matching one declared choice without regard to case.
	EnumKind Kind = "enum"
)

// Value holds one immutable typed value. Value{} denotes absence, distinct
// from an empty string, an empty list, numeric zero, and false.
type Value struct {
	kind    Kind
	text    string
	integer int64
	double  float64
	boolean bool
	list    []string
}

// Present reports whether the value was supplied, including explicit empties.
func (v Value) Present() bool {
	return v.kind != ""
}

// Kind returns the value's type, or the empty kind for absence.
// Enum parameters use StringKind values.
func (v Value) Kind() Kind {
	return v.kind
}

// AsString returns the literal string and whether this is a string value.
func (v Value) AsString() (string, bool) {
	if v.kind != StringKind {
		return "", false
	}
	return v.text, true
}

// AsInt returns the exact signed 32-bit integer and whether this is an int value.
func (v Value) AsInt() (int32, bool) {
	if v.kind != IntKind {
		return 0, false
	}
	return int32(v.integer), true
}

// AsLong returns the exact signed 64-bit integer and whether this is a long value.
func (v Value) AsLong() (int64, bool) {
	if v.kind != LongKind {
		return 0, false
	}
	return v.integer, true
}

// AsDouble returns the finite number and whether this is a double value.
func (v Value) AsDouble() (float64, bool) {
	if v.kind != DoubleKind {
		return 0, false
	}
	return v.double, true
}

// AsBool returns the boolean and whether this is a boolean value.
func (v Value) AsBool() (bool, bool) {
	if v.kind != BoolKind {
		return false, false
	}
	return v.boolean, true
}

// AsStringList returns a copy of the items and whether this is a list value.
// For a present empty list, the returned slice may be nil.
func (v Value) AsStringList() ([]string, bool) {
	if v.kind != StringListKind {
		return nil, false
	}
	return slices.Clone(v.list), true
}

// StringValue constructs a literal string without trimming or expansion.
// Invalid UTF-8 returns an InvalidValueCategory error.
func StringValue(value string) (Value, error) {
	if !utf8.ValidString(value) {
		return Value{}, valueError("value", "must be valid UTF-8")
	}
	return Value{
		kind: StringKind,
		text: value,
	}, nil
}

// IntValue constructs a signed 32-bit integer after checking its range.
// Out-of-range input returns an InvalidValueCategory error without narrowing it.
func IntValue(value int64) (Value, error) {
	if value < math.MinInt32 || value > math.MaxInt32 {
		return Value{}, valueError("value", "must fit a signed 32-bit integer")
	}
	return Value{
		kind:    IntKind,
		integer: value,
	}, nil
}

// LongValue constructs an exact signed 64-bit integer.
func LongValue(value int64) Value {
	return Value{
		kind:    LongKind,
		integer: value,
	}
}

// DoubleValue constructs a finite binary floating-point value, preserving
// negative zero. NaN and infinities return an InvalidValueCategory error.
func DoubleValue(value float64) (Value, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return Value{}, valueError("value", "must be finite")
	}
	return Value{
		kind:   DoubleKind,
		double: value,
	}, nil
}

// BoolValue constructs a present boolean, including false.
func BoolValue(value bool) Value {
	return Value{
		kind:    BoolKind,
		boolean: value,
	}
}

// StringListValue copies an ordered list of literal strings. A nil slice is a
// present empty list. Invalid UTF-8 in any item returns an InvalidValueCategory error.
func StringListValue(value []string) (Value, error) {
	for _, item := range value {
		if !utf8.ValidString(item) {
			return Value{}, valueError("value", "items must be valid UTF-8")
		}
	}
	return Value{
		kind: StringListKind,
		list: slices.Clone(value),
	}, nil
}

// NumberValue constructs a finite recipe number, preserving negative zero.
// NaN and infinities return an InvalidValueCategory error.
func NumberValue(value float64) (Value, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return Value{}, valueError("value", "must be finite")
	}
	return Value{kind: NumberKind, double: value}, nil
}

// AsNumber returns the finite number and whether this is a recipe number.
func (v Value) AsNumber() (float64, bool) {
	if v.kind != NumberKind {
		return 0, false
	}
	return v.double, true
}

// BigIntValue copies an arbitrary precision recipe integer. Nil means zero.
func BigIntValue(value *big.Int) Value {
	text := "0"
	if value != nil {
		text = value.String()
	}
	return Value{kind: BigIntKind, text: text}
}

// AsBigInt returns a copy of the integer and whether this is a recipe bigint.
func (v Value) AsBigInt() (*big.Int, bool) {
	if v.kind != BigIntKind {
		return nil, false
	}
	value, ok := new(big.Int).SetString(v.text, 10)
	return value, ok
}
