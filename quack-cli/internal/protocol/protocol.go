package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
)

// DescribeRequest returns a fresh JSON line requesting the app's catalog.
func DescribeRequest() []byte {
	return []byte("{\"method\":\"list_capabilities\"}\n")
}

// DecodeHello checks that a hello frame advertises protocol 1 and the selected
// app package, then returns the app version. A missing version returns an empty
// string. Missing required, null, incorrectly typed, or incompatible fields fail.
// The package is compared literally without Android syntax validation. Unknown
// fields are ignored. Invalid UTF-8 or unpaired Unicode surrogate escapes fail.
func DecodeHello(data []byte, packageName string) (string, error) {
	frame, err := protocolObject(data, "hello frame")
	if err != nil {
		return "", err
	}
	hello, err := objectField(frame, "hello", "hello")
	if err != nil {
		return "", err
	}
	var version int
	if err := protocolField(hello, "protocol", "hello.protocol", &version, true); err != nil {
		return "", err
	}
	if version != 1 {
		return "", fmt.Errorf("hello.protocol: app uses protocol %d; this client supports protocol 1", version)
	}
	app, err := objectField(hello, "app", "hello.app")
	if err != nil {
		return "", err
	}
	var name string
	if err := protocolField(app, "package", "hello.app.package", &name, true); err != nil {
		return "", err
	}
	if name != packageName {
		return "", fmt.Errorf("hello.app.package: expected selected app %q, received %q", packageName, name)
	}
	var appVersion string
	if err := protocolField(app, "version", "hello.app.version", &appVersion, false); err != nil {
		return "", err
	}
	return appVersion, nil
}

// DecodeCatalog translates an app's catalog response into validated action
// definitions with source as their provenance. It preserves exact integer
// defaults and distinguishes absent defaults from empty values. Invalid fields,
// unsupported types, and invalid definitions return an error and an empty catalog.
// Unknown fields are ignored. Returned definitions do not retain data. The source
// label must be nonempty UTF-8 when the response contains action definitions.
func DecodeCatalog(data []byte, source string) (domain.Catalog, error) {
	frame, err := protocolObject(data, "catalog frame")
	if err != nil {
		return domain.Catalog{}, err
	}
	result, err := objectField(frame, "result", "result")
	if err != nil {
		return domain.Catalog{}, err
	}
	var entries []json.RawMessage
	if err := protocolField(result, "capabilities", "result.capabilities", &entries, true); err != nil {
		return domain.Catalog{}, err
	}
	capabilities := make([]domain.Capability, 0, len(entries))
	for i, entry := range entries {
		capability, err := decodeAction(entry, source, fmt.Sprintf("result.capabilities[%d]", i))
		if err != nil {
			return domain.Catalog{}, err
		}
		capabilities = append(capabilities, capability)
	}
	catalog, err := domain.NewCatalog(capabilities)
	if err != nil {
		return domain.Catalog{}, fmt.Errorf("result.capabilities: %w", err)
	}
	return catalog, nil
}

func decodeAction(data []byte, source string, path string) (domain.Capability, error) {
	fields, err := protocolObject(data, path)
	if err != nil {
		return domain.Capability{}, err
	}
	var name, kind, description string
	for _, field := range []struct {
		name string
		dest *string
	}{
		{
			"id",
			&name,
		},
		{
			"kind",
			&kind,
		},
		{
			"description",
			&description,
		},
	} {
		if err := protocolField(fields, field.name, path+"."+field.name, field.dest, true); err != nil {
			return domain.Capability{}, err
		}
	}
	path += fmt.Sprintf(" action %q", name)
	if kind != "action" {
		return domain.Capability{}, fmt.Errorf("%s.kind: expected action, received %q", path, kind)
	}
	id, err := domain.NewCapabilityID(domain.ActionKind, name)
	if err != nil {
		return domain.Capability{}, fmt.Errorf("%s.id: %w", path, err)
	}
	var declarations []json.RawMessage
	if err := protocolField(fields, "params", path+".params", &declarations, true); err != nil {
		return domain.Capability{}, err
	}
	parameters := make([]domain.Parameter, 0, len(declarations))
	for i, declaration := range declarations {
		parameter, err := decodeParameter(declaration, fmt.Sprintf("%s.params[%d]", path, i))
		if err != nil {
			return domain.Capability{}, err
		}
		parameters = append(parameters, parameter)
	}
	capability, err := domain.NewCapability(domain.CapabilitySpec{
		ID:          id,
		Description: description,
		Parameters:  parameters,
		Source:      source,
	})
	if err != nil {
		return domain.Capability{}, fmt.Errorf("%s: %w", path, err)
	}
	return capability, nil
}

func decodeParameter(data []byte, path string) (domain.Parameter, error) {
	fields, err := protocolObject(data, path)
	if err != nil {
		return domain.Parameter{}, err
	}
	var spec domain.ParameterSpec
	var wireType string
	if err := protocolField(fields, "name", path+".name", &spec.Name, true); err != nil {
		return domain.Parameter{}, err
	}
	path += fmt.Sprintf(" parameter %q", spec.Name)
	if err := protocolField(fields, "type", path+".type", &wireType, true); err != nil {
		return domain.Parameter{}, err
	}
	switch wireType {
	case "string", "int", "long", "double", "string_list", "enum":
		spec.Kind = domain.Kind(wireType)
	case "boolean":
		spec.Kind = domain.BoolKind
	default:
		return domain.Parameter{}, fmt.Errorf("%s.type: unsupported parameter type %q", path, wireType)
	}
	if err := protocolField(fields, "required", path+".required", &spec.Required, true); err != nil {
		return domain.Parameter{}, err
	}
	if err := protocolField(fields, "description", path+".description", &spec.Description, true); err != nil {
		return domain.Parameter{}, err
	}
	if err := protocolField(fields, "env", path+".env", &spec.Environment, false); err != nil {
		return domain.Parameter{}, err
	}
	if _, ok := fields["choices"]; ok {
		spec.Choices, err = protocolStrings(fields["choices"], path+".choices")
		if err != nil {
			return domain.Parameter{}, err
		}
	}
	if _, ok := fields["hints"]; ok {
		spec.Hints, err = protocolStrings(fields["hints"], path+".hints")
		if err != nil {
			return domain.Parameter{}, err
		}
	}
	if value, ok := fields["default"]; ok {
		spec.Default, err = decodeDefault(value, spec.Kind)
		if err != nil {
			return domain.Parameter{}, fmt.Errorf("%s.default: %w", path, err)
		}
	}
	parameter, err := domain.NewParameter(spec)
	if err != nil {
		return domain.Parameter{}, fmt.Errorf("%s: %w", path, err)
	}
	return parameter, nil
}

func decodeDefault(data []byte, kind domain.Kind) (domain.Value, error) {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return domain.Value{}, fmt.Errorf("null is not a parameter value; omit default for absence")
	}
	switch kind {
	case domain.StringKind, domain.EnumKind:
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return domain.Value{}, err
		}
		return domain.StringValue(value)
	case domain.IntKind, domain.LongKind:
		var value int64
		if err := json.Unmarshal(data, &value); err != nil {
			return domain.Value{}, fmt.Errorf("expected a signed integer in range: %w", err)
		}
		if kind == domain.IntKind {
			return domain.IntValue(value)
		}
		return domain.LongValue(value), nil
	case domain.DoubleKind:
		var value float64
		if err := json.Unmarshal(data, &value); err != nil {
			return domain.Value{}, err
		}
		return domain.DoubleValue(value)
	case domain.BoolKind:
		var value bool
		if err := json.Unmarshal(data, &value); err != nil {
			return domain.Value{}, err
		}
		return domain.BoolValue(value), nil
	case domain.StringListKind:
		value, err := protocolStrings(data, "list")
		if err != nil {
			return domain.Value{}, err
		}
		return domain.StringListValue(value)
	default:
		return domain.Value{}, fmt.Errorf("unsupported parameter type %q", kind)
	}
}

func protocolObject(data []byte, path string) (map[string]json.RawMessage, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("%s: expected UTF-8 JSON", path)
	}
	if err := checkSurrogates(data); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, fmt.Errorf("%s: expected a JSON object: %w", path, err)
	}
	if fields == nil {
		return nil, fmt.Errorf("%s: expected a JSON object, received null", path)
	}
	return fields, nil
}

func objectField(fields map[string]json.RawMessage, name string, path string) (map[string]json.RawMessage, error) {
	value, ok := fields[name]
	if !ok {
		return nil, fmt.Errorf("%s: missing required object", path)
	}
	return protocolObject(value, path)
}

func protocolField(fields map[string]json.RawMessage, name string, path string, dest any, required bool) error {
	value, ok := fields[name]
	if !ok {
		if required {
			return fmt.Errorf("%s: missing required field", path)
		}
		return nil
	}
	return protocolValue(value, path, dest)
}

func protocolValue(value []byte, path string, dest any) error {
	if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
		return fmt.Errorf("%s: null is not supported; omit optional fields", path)
	}
	if err := json.Unmarshal(value, dest); err != nil {
		return fmt.Errorf("%s: invalid field type: %w", path, err)
	}
	return nil
}

func protocolStrings(data []byte, path string) ([]string, error) {
	var items []json.RawMessage
	if err := protocolValue(data, path, &items); err != nil {
		return nil, err
	}
	values := make([]string, len(items))
	for i, item := range items {
		if err := protocolValue(item, fmt.Sprintf("%s[%d]", path, i), &values[i]); err != nil {
			return nil, err
		}
	}
	return values, nil
}

// encoding/json replaces unpaired surrogate escapes with U+FFFD. Check the
// original escapes first so malformed identifiers and values cannot be changed.
func checkSurrogates(data []byte) error {
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		i++
		if i >= len(data) || data[i] != 'u' {
			continue
		}
		if i+4 >= len(data) {
			return fmt.Errorf("incomplete Unicode escape")
		}
		value, err := strconv.ParseUint(string(data[i+1:i+5]), 16, 16)
		if err != nil {
			return fmt.Errorf("invalid Unicode escape")
		}
		i += 4
		if value >= 0xdc00 && value <= 0xdfff {
			return fmt.Errorf("unpaired Unicode surrogate")
		}
		if value < 0xd800 || value > 0xdbff {
			continue
		}
		if i+6 >= len(data) || data[i+1] != '\\' || data[i+2] != 'u' {
			return fmt.Errorf("unpaired Unicode surrogate")
		}
		low, err := strconv.ParseUint(string(data[i+3:i+7]), 16, 16)
		if err != nil || low < 0xdc00 || low > 0xdfff {
			return fmt.Errorf("unpaired Unicode surrogate")
		}
		i += 6
	}
	return nil
}
