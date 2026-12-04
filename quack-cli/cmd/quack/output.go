package main

import (
	"encoding/json"
	"io"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
)

type deviceOutput struct {
	Serial   string             `json:"serial"`
	State    domain.DeviceState `json:"state"`
	Model    string             `json:"model"`
	Packages []string           `json:"packages"`
	Problem  string             `json:"problem,omitempty"`
}

type parameterOutput struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Kind        domain.Kind `json:"kind"`
	Required    bool        `json:"required"`
	Default     any         `json:"default,omitempty"`
	Choices     []string    `json:"choices"`
	Hints       []string    `json:"hints"`
	Environment string      `json:"environment"`
}

type capabilityOutput struct {
	Name        string                `json:"name"`
	Kind        domain.CapabilityKind `json:"kind"`
	Description string                `json:"description"`
	Source      string                `json:"source"`
	Parameters  []parameterOutput     `json:"parameters"`
}

func writeCatalog(w io.Writer, target domain.Target, catalog domain.Catalog) error {
	capabilities := []capabilityOutput{}
	for _, capability := range catalog.All() {
		parameters := []parameterOutput{}
		for _, p := range capability.Parameters() {
			parameters = append(parameters, parameterOutput{
				Name:        p.Name(),
				Description: p.Description(),
				Kind:        p.Kind(),
				Required:    p.Required(),
				Default:     defaultValue(p.Default()),
				Choices:     append([]string{}, p.Choices()...),
				Hints:       append([]string{}, p.Hints()...),
				Environment: p.Environment(),
			})
		}
		capabilities = append(capabilities, capabilityOutput{
			capability.ID().Name(),
			capability.ID().Kind(),
			capability.Description(),
			capability.Source(),
			parameters,
		})
	}
	return writeJSON(w, struct {
		Type         string             `json:"type"`
		Device       string             `json:"device"`
		App          string             `json:"app"`
		Capabilities []capabilityOutput `json:"capabilities"`
	}{
		"catalog",
		target.Serial,
		target.Package,
		capabilities,
	})
}

func defaultValue(value domain.Value) any {
	switch value.Kind() {
	case domain.StringKind:
		v, _ := value.AsString()
		return v
	case domain.IntKind:
		v, _ := value.AsInt()
		return v
	case domain.LongKind:
		v, _ := value.AsLong()
		return v
	case domain.DoubleKind:
		v, _ := value.AsDouble()
		return v
	case domain.NumberKind:
		v, _ := value.AsNumber()
		return v
	case domain.BigIntKind:
		v, _ := value.AsBigInt()
		return json.Number(v.String())
	case domain.BoolKind:
		v, _ := value.AsBool()
		return v
	case domain.StringListKind:
		v, _ := value.AsStringList()
		return append([]string{}, v...)
	default:
		return nil
	}
}

func writeJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	return encoder.Encode(value)
}

type initializationFileOutput struct {
	Path    string `json:"path"`
	Created bool   `json:"created"`
	Updated bool   `json:"updated"`
}
