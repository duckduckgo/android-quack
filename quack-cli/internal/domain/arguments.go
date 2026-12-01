package domain

import (
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"math"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Input holds untrusted input until resolution. Input{} is invalid.
// Constructors copy supported lists and bigints. Do not mutate them during construction.
type Input struct {
	value any
	mode  inputMode
}
type inputMode uint8

const (
	textMode inputMode = iota + 1
	literalMode
	fallbackMode
)

// TextInput supplies text for type-directed parsing during resolution. Scalars
// expand ${NAME} before parsing. Lists parse as JSON string arrays, then expand
// each item. Expansion is single-pass; $${NAME} produces literal ${NAME}.
func TextInput(text string) Input {
	return Input{
		value: text,
		mode:  textMode,
	}
}

// LiteralInput accepts strings, booleans, signed Go integers, json.Number,
// float64 numbers, *big.Int recipe integers, []string or []any string lists,
// and present Values without expansion. Resolution rejects nil, absent Values,
// unsupported types, and mismatched types rather than coercing them.
// Android integers never accept float64 values. Recipe bigints accept safe integral numbers.
// JSON callers must decode numbers with json.Decoder.UseNumber.
func LiteralInput(value any) Input {
	return Input{
		value: copyInput(value),
		mode:  literalMode,
	}
}
func copyInput(value any) any {
	switch v := value.(type) {
	case *big.Int:
		if v != nil {
			return new(big.Int).Set(v)
		}
		return (*big.Int)(nil)
	case []string:
		return slices.Clone(v)
	case []any:
		return slices.Clone(v)
	default:
		return value
	}
}

// ArgumentContext supplies host environment and target expansion variables.
// TargetVariables overrides Environment during expansion only; an empty target
// value means unavailable. Do not mutate either map during resolution.
type ArgumentContext struct {
	Environment     map[string]string
	TargetVariables map[string]string
}

// ArgumentSource identifies where a resolved value came from.
type ArgumentSource string

const (
	// ExplicitSource identifies a supplied input, including an empty value.
	ExplicitSource ArgumentSource = "explicit"
	// EnvironmentSource identifies a nonempty bound host variable.
	EnvironmentSource ArgumentSource = "environment"
	// DefaultSource identifies the declared default.
	DefaultSource ArgumentSource = "default"
	// AbsentSource identifies optional absence without a fallback.
	AbsentSource ArgumentSource = "absent"
)

// ResolvedArgument holds a validated value and its provenance.
type ResolvedArgument struct {
	Value  Value
	Source ArgumentSource
	// EnvironmentDerived reports an environment fallback or variable substitution,
	// including substitutions from selected-target variables.
	EnvironmentDerived bool
}

// ArgumentProblem identifies a failure without retaining supplied contents.
// Variable is set only for a syntactically valid missing reference.
// Source is empty for assignment, definition, and unknown-key problems.
type ArgumentProblem struct {
	Category  ErrorCategory
	Parameter string
	Field     string
	Variable  string
	Source    ArgumentSource
}

// Error describes the failure without including supplied contents.
func (p ArgumentProblem) Error() string {
	return fmt.Sprintf("%s: parameter %q: %s", p.Category, p.Parameter, p.Field)
}

// ParseTextArguments splits name=value tokens at the first equals sign.
// Names must satisfy ParameterSpec.Name. Empty values remain explicit input.
// Values are not validated until resolution. Problems follow token order.
// Any problem discards the parsed map. The returned map belongs to the caller.
func ParseTextArguments(tokens []string) (map[string]Input, []ArgumentProblem) {
	inputs := make(map[string]Input, len(tokens))
	var problems []ArgumentProblem
	for _, token := range tokens {
		name, text, ok := strings.Cut(token, "=")
		if !ok || name == "" || !utf8.ValidString(name) || strings.HasPrefix(name, "-") || strings.ContainsFunc(name, unicode.IsSpace) {
			problems = append(problems, ArgumentProblem{
				Category: MalformedArgumentCategory,
				Field:    "argument",
			})
			continue
		}
		if _, exists := inputs[name]; exists {
			problems = append(problems, ArgumentProblem{
				Category:  DuplicateArgumentCategory,
				Parameter: name,
				Field:     "argument",
			})
			continue
		}
		inputs[name] = TextInput(text)
	}
	if len(problems) > 0 {
		return nil, problems
	}
	return inputs, nil
}

// ResolveArguments chooses explicit input, a nonempty bound host variable, a
// default, then absence. An invalid chosen value never falls through.
// Successful fields remain available when other fields fail. Any problem must
// prevent preparation for execution. Optional absence has AbsentSource.
//
// Definition problems follow declaration order, then sorted unknown keys,
// then value problems in declaration order. Duplicate definitions have no
// resolved entry. Returned maps and problem slices belong to the caller.
// Callers must not mutate supplied collections during resolution.
func ResolveArguments(
	parameters []Parameter,
	supplied map[string]Input,
	argumentContext ArgumentContext,
) (map[string]ResolvedArgument, []ArgumentProblem) {
	resolved := make(map[string]ResolvedArgument, len(parameters))
	var problems []ArgumentProblem
	counts := make(map[string]int, len(parameters))
	for _, p := range parameters {
		if p.valid {
			counts[p.Name()]++
		}
	}
	seen := map[string]bool{}
	for _, p := range parameters {
		if !p.valid {
			problems = append(problems, ArgumentProblem{
				Category: InvalidParameterCategory,
				Field:    "parameter",
			})
			continue
		}
		if counts[p.Name()] > 1 && !seen[p.Name()] {
			problems = append(problems, ArgumentProblem{
				Category:  DuplicateParameterCategory,
				Parameter: p.Name(),
				Field:     "parameter",
			})
		}
		seen[p.Name()] = true
	}
	unknown := []string{}
	for name := range supplied {
		if counts[name] == 0 {
			unknown = append(unknown, name)
		}
	}
	sort.Strings(unknown)
	for _, name := range unknown {
		problems = append(problems, ArgumentProblem{
			Category:  UnknownArgumentCategory,
			Parameter: name,
			Field:     "argument",
		})
	}
	for _, p := range parameters {
		if !p.valid || counts[p.Name()] != 1 {
			continue
		}
		input, explicit := supplied[p.Name()]
		source := ExplicitSource
		var value Value
		var environmentDerived bool
		var problem *ArgumentProblem
		switch {
		case explicit:
			value, environmentDerived, problem = convertInput(p.Kind(), input, argumentContext)
		case p.Environment() != "" && argumentContext.Environment[p.Environment()] != "":
			source = EnvironmentSource
			value, environmentDerived, problem = convertInput(p.Kind(), Input{
				value: argumentContext.Environment[p.Environment()],
				mode:  fallbackMode,
			}, ArgumentContext{})
		default:
			value = p.Default()
			source = DefaultSource
			if !value.Present() {
				source = AbsentSource
			}
		}
		if problem == nil {
			if err := p.Validate(value); err != nil {
				e := err.(*ValidationError)
				problem = &ArgumentProblem{
					Category: e.Category,
					Field:    e.Field,
				}
			}
		}
		if problem != nil {
			problem.Parameter = p.Name()
			problem.Source = source
			problems = append(problems, *problem)
			continue
		}
		resolved[p.Name()] = ResolvedArgument{
			Value:              value,
			Source:             source,
			EnvironmentDerived: environmentDerived || source == EnvironmentSource,
		}
	}
	return resolved, problems
}

func invalidArgument() *ArgumentProblem {
	return &ArgumentProblem{
		Category: InvalidValueCategory,
		Field:    "value",
	}
}
func convertInput(kind Kind, input Input, argumentContext ArgumentContext) (Value, bool, *ArgumentProblem) {
	environmentDerived := false
	expandText := func(text string) (string, *ArgumentProblem) {
		expanded, substituted, problem := expandArgument(text, argumentContext)
		environmentDerived = environmentDerived || substituted
		return expanded, problem
	}
	raw := input.value
	expand := input.mode == textMode
	if input.mode == 0 {
		return Value{}, false, &ArgumentProblem{
			Category: InvalidInputCategory,
			Field:    "input",
		}
	}
	if input.mode == textMode || input.mode == fallbackMode {
		text := raw.(string)
		if !utf8.ValidString(text) {
			return Value{}, false, invalidArgument()
		}
		// Parse before expansion so a replacement cannot introduce list elements.
		if kind == StringListKind {
			if !jsontext.Value(text).IsValid() {
				return Value{}, false, invalidArgument()
			}
			var decoded any
			if err := json.Unmarshal([]byte(text), &decoded); err != nil {
				return Value{}, false, invalidArgument()
			}
			raw = decoded
		} else {
			if expand {
				var problem *ArgumentProblem
				text, problem = expandText(text)
				if problem != nil {
					return Value{}, false, problem
				}
			}
			switch kind {
			case IntKind, LongKind:
				number, err := strconv.ParseInt(text, 10, 64)
				if err != nil {
					return Value{}, false, invalidArgument()
				}
				raw = number
			case DoubleKind, NumberKind:
				number, err := strconv.ParseFloat(text, 64)
				if err != nil {
					return Value{}, false, invalidArgument()
				}
				raw = number
			case BigIntKind:
				number, ok := new(big.Int).SetString(text, 10)
				if !ok {
					return Value{}, false, invalidArgument()
				}
				raw = number
			case BoolKind:
				if text != "true" && text != "false" {
					return Value{}, false, invalidArgument()
				}
				raw = text == "true"
			default:
				raw = text
			}
			expand = false
		}
	}
	if raw == nil {
		return Value{}, false, invalidArgument()
	}
	// Trusted Values are accepted only as literal programmatic arguments.
	if existing, ok := raw.(Value); ok {
		if input.mode != literalMode || !existing.Present() {
			return Value{}, false, invalidArgument()
		}
		if kind == NumberKind && existing.Kind() == BigIntKind {
			raw, _ = existing.AsBigInt()
		} else if kind == BigIntKind && existing.Kind() == NumberKind {
			raw, _ = existing.AsNumber()
		} else {
			return existing, false, nil
		}
	}
	var value Value
	var err error
	switch kind {
	case StringKind, EnumKind:
		text, ok := raw.(string)
		if !ok {
			return Value{}, false, invalidArgument()
		}
		value, err = StringValue(text)
	case IntKind, LongKind:
		var number int64
		switch v := raw.(type) {
		case *big.Int:
			if v == nil || !v.IsInt64() {
				return Value{}, false, invalidArgument()
			}
			number = v.Int64()
		case int:
			number = int64(v)
		case int8:
			number = int64(v)
		case int16:
			number = int64(v)
		case int32:
			number = int64(v)
		case int64:
			number = v
		case json.Number:
			if !jsontext.Value(v).IsValid() {
				return Value{}, false, invalidArgument()
			}
			number, err = strconv.ParseInt(string(v), 10, 64)
		default:
			return Value{}, false, invalidArgument()
		}
		if err == nil {
			if kind == IntKind {
				value, err = IntValue(number)
			} else {
				value = LongValue(number)
			}
		}
	case DoubleKind, NumberKind:
		var number float64
		switch v := raw.(type) {
		case float64:
			number = v
		case json.Number:
			if !jsontext.Value(v).IsValid() {
				return Value{}, false, invalidArgument()
			}
			number, err = strconv.ParseFloat(string(v), 64)
		case *big.Int:
			if v == nil || !safeBigInt(v) {
				return Value{}, false, invalidArgument()
			}
			number = float64(v.Int64())
		case int:
			if kind != NumberKind || int64(v) < -9007199254740991 || int64(v) > 9007199254740991 {
				return Value{}, false, invalidArgument()
			}
			number = float64(v)
		case int8:
			if kind != NumberKind {
				return Value{}, false, invalidArgument()
			}
			number = float64(v)
		case int16:
			if kind != NumberKind {
				return Value{}, false, invalidArgument()
			}
			number = float64(v)
		case int32:
			if kind != NumberKind {
				return Value{}, false, invalidArgument()
			}
			number = float64(v)
		case int64:
			if kind != NumberKind || v < -9007199254740991 || v > 9007199254740991 {
				return Value{}, false, invalidArgument()
			}
			number = float64(v)
		default:
			return Value{}, false, invalidArgument()
		}
		if err == nil {
			if kind == NumberKind {
				value, err = NumberValue(number)
			} else {
				value, err = DoubleValue(number)
			}
		}
	case BigIntKind:
		var integer *big.Int
		switch v := raw.(type) {
		case *big.Int:
			if v == nil {
				return Value{}, false, invalidArgument()
			}
			integer = v
		case json.Number:
			if !jsontext.Value(v).IsValid() {
				return Value{}, false, invalidArgument()
			}
			var ok bool
			integer, ok = new(big.Int).SetString(string(v), 10)
			if !ok {
				return Value{}, false, invalidArgument()
			}
		case float64:
			if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || math.Abs(v) > 9007199254740991 {
				return Value{}, false, invalidArgument()
			}
			integer = big.NewInt(int64(v))
		case int:
			integer = big.NewInt(int64(v))
		case int8:
			integer = big.NewInt(int64(v))
		case int16:
			integer = big.NewInt(int64(v))
		case int32:
			integer = big.NewInt(int64(v))
		case int64:
			integer = big.NewInt(v)
		default:
			return Value{}, false, invalidArgument()
		}
		value = BigIntValue(integer)
	case BoolKind:
		boolean, ok := raw.(bool)
		if !ok {
			return Value{}, false, invalidArgument()
		}
		value = BoolValue(boolean)
	case StringListKind:
		var items []string
		switch v := raw.(type) {
		case []string:
			items = slices.Clone(v)
		case []any:
			items = make([]string, len(v))
			for i, item := range v {
				text, ok := item.(string)
				if !ok {
					return Value{}, false, invalidArgument()
				}
				items[i] = text
			}
		default:
			return Value{}, false, invalidArgument()
		}
		if expand {
			for i, text := range items {
				var problem *ArgumentProblem
				items[i], problem = expandText(text)
				if problem != nil {
					return Value{}, false, problem
				}
			}
		}
		value, err = StringListValue(items)
	default:
		return Value{}, false, invalidArgument()
	}
	if err != nil {
		return Value{}, false, invalidArgument()
	}
	return value, environmentDerived, nil
}

func expandArgument(text string, argumentContext ArgumentContext) (string, bool, *ArgumentProblem) {
	substituted := false
	if !utf8.ValidString(text) {
		return "", false, invalidArgument()
	}
	var out strings.Builder
	for {
		at := strings.IndexByte(text, '$')
		if at < 0 || at == len(text)-1 {
			out.WriteString(text)
			return out.String(), substituted, nil
		}
		out.WriteString(text[:at])
		switch text[at+1] {
		case '$':
			if strings.HasPrefix(text[at+2:], "{") {
				out.WriteString("${")
				text = text[at+3:]
			} else {
				out.WriteByte('$')
				text = text[at+1:]
			}
		case '{':
			end := strings.IndexByte(text[at:], '}')
			if end < 0 {
				return "", false, &ArgumentProblem{
					Category: InvalidExpansionCategory,
					Field:    "value",
				}
			}
			name := text[at+2 : at+end]
			if !identifier(name) {
				return "", false, &ArgumentProblem{
					Category: InvalidExpansionCategory,
					Field:    "value",
				}
			}
			replacement, ok := argumentContext.Environment[name]
			if targetValue, reserved := argumentContext.TargetVariables[name]; reserved {
				replacement = targetValue
				ok = replacement != ""
			}
			if !ok {
				return "", false, &ArgumentProblem{
					Category: UnsetVariableCategory,
					Field:    "value",
					Variable: name,
				}
			}
			substituted = true
			// Write replacements directly so their placeholders remain literal.
			out.WriteString(replacement)
			text = text[at+end+1:]
		default:
			out.WriteByte('$')
			text = text[at+1:]
		}
	}
}

func safeBigInt(value *big.Int) bool {
	return value.IsInt64() && value.Int64() >= -9007199254740991 && value.Int64() <= 9007199254740991
}
