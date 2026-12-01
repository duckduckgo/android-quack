package recipe

import (
	_ "embed"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"

	"github.com/dop251/goja"
)

//go:embed json.js
var jsonSource string

const jsonBridgeName = "__quackJSON"

func installJSON(vm *goja.Runtime) error {
	bridge, err := vm.RunString(jsonSource)
	if err != nil {
		return fmt.Errorf("install recipe JSON: %w", err)
	}
	return vm.GlobalObject().DefineDataProperty(jsonBridgeName, bridge, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
}

func parseJSON(vm *goja.Runtime, raw json.RawMessage) (goja.Value, error) {
	if raw == nil {
		return goja.Undefined(), nil
	}
	bridge, ok := vm.Get(jsonBridgeName).(*goja.Object)
	if !ok {
		return nil, fmt.Errorf("recipe JSON is not installed")
	}
	parse, ok := goja.AssertFunction(bridge.Get("parse"))
	if !ok {
		return nil, fmt.Errorf("recipe JSON is not installed")
	}
	value, err := parse(goja.Undefined(), vm.ToValue(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("parse recipe JSON: %w", err)
	}
	if !jsontext.Value(raw).IsValid() {
		return nil, fmt.Errorf("parse recipe JSON: invalid JSON or Unicode")
	}
	return value, nil
}

func stringifyJSON(vm *goja.Runtime, value goja.Value) (json.RawMessage, error) {
	bridge, ok := vm.Get(jsonBridgeName).(*goja.Object)
	if !ok {
		return nil, fmt.Errorf("recipe JSON is not installed")
	}
	stringify, ok := goja.AssertFunction(bridge.Get("stringify"))
	if !ok {
		return nil, fmt.Errorf("recipe JSON is not installed")
	}
	encoded, err := stringify(goja.Undefined(), value)
	if err != nil {
		return nil, fmt.Errorf("encode recipe data: %w", err)
	}
	if goja.IsUndefined(encoded) {
		return nil, nil
	}
	raw := json.RawMessage(encoded.String())
	if !jsontext.Value(raw).IsValid() {
		return nil, fmt.Errorf("encode recipe data: invalid JSON or Unicode")
	}
	return raw, nil
}
