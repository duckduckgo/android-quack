package recipe

import (
	"encoding/json"
	"testing"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJSONParsePreservesIntegerTokens(t *testing.T) {
	vm := goja.New()
	require.NoError(t, installJSON(vm))
	input := json.RawMessage(
		`{"max":9223372036854775807,"min":-9223372036854775808,"safe":9007199254740991,"unsafe":9007199254740992,"negativeZero":-0,"decimal":9223372036854775807.0,"exponent":9223372036854775807e0,"huge":123456789012345678901234567890}`,
	)

	value, err := parseJSON(vm, input)

	require.NoError(t, err)
	require.NoError(t, vm.Set("data", value))
	observed, err := vm.RunString(
		`[typeof data.max,data.max.toString(),typeof data.min,data.min.toString(),typeof data.safe,typeof data.unsafe,Object.is(data.negativeZero,-0),typeof data.decimal,typeof data.exponent,data.huge.toString()].join("|")`,
	)
	require.NoError(t, err)
	assert.Equal(
		t,
		"bigint|9223372036854775807|bigint|-9223372036854775808|number|bigint|true|number|number|123456789012345678901234567890",
		observed.String(),
	)
}

func TestJSONParseReviverAndPrototypeProperties(t *testing.T) {
	vm := goja.New()
	require.NoError(t, installJSON(vm))
	source := `(() => {
        const calls = [];
        const value = JSON.parse('{"__proto__":{"x":1},"n":9223372036854775807,"drop":2,"a":[3]}', function (key, value) {
            calls.push([key, typeof value, key === "0" ? Array.isArray(this) : true]);
            if (key === "drop" || key === "0") return undefined;
            if (key === "n") return value + 1n;
            return value;
        });
        return JSON.stringify({value, calls, ordinary: Object.getPrototypeOf(value) === Object.prototype,
            own: Object.hasOwn(value, "__proto__"), hole: !(0 in value.a)});
    })()`

	value, err := vm.RunString(source)

	require.NoError(t, err)
	assert.Equal(
		t,
		`{"value":{"__proto__":{"x":1},"n":9223372036854775808,"a":[null]},"calls":[["x","number",true],["__proto__","object",true],["n","bigint",true],["drop","number",true],["0","number",true],["a","object",true],["","object",true]],"ordinary":true,"own":true,"hole":true}`,
		value.String(),
	)
}

func TestJSONParseRejectsInvalidJSON(t *testing.T) {
	inputs := []string{`01`, `1.2.3`, `1e+`, `1n`, `+1`, `NaN`, `Infinity`, `[1,]`, `{"x":1,}`, `{}[]`, `"\x20"`, `"\uXXXX"`, "\ufeff1"}
	for _, input := range inputs {
		t.Run(input, func(t *testing.T) {
			vm := goja.New()
			require.NoError(t, installJSON(vm))

			_, err := parseJSON(vm, json.RawMessage(input))

			var exception *goja.Exception
			require.ErrorAs(t, err, &exception)
			assert.Equal(t, "SyntaxError", exception.Value().ToObject(vm).Get("name").String())
		})
	}
}

func TestJSONStringifyPreservesNativeBehaviorAndBigInts(t *testing.T) {
	tests := []struct {
		name     string
		source   string
		expected string
	}{
		{
			"nested",
			`JSON.stringify({x:9223372036854775807n,a:[undefined,-9223372036854775808n],missing:undefined})`,
			`{"x":9223372036854775807,"a":[null,-9223372036854775808]}`,
		},
		{"replacer observes bigint", `JSON.stringify({x:1n,y:2n},function(k,v){return typeof v==="bigint"?v+1n:v;})`, `{"x":2,"y":3}`},
		{"replacer holder", `JSON.stringify({x:1n,y:2n},function(k,v){return k==="x"?this.y:v;})`, `{"x":2,"y":2}`},
		{"array replacer", `JSON.stringify({x:1n,y:{x:2n,z:3n}},["y","x","x"])`, `{"y":{"x":2},"x":1}`},
		{"array replacer inherited", `JSON.stringify(Object.create({x:1n},{y:{value:2n}}),["y","x"])`, `{"y":2,"x":1}`},
		{"array replacer numeric order", `JSON.stringify({"2":2n,"1":1n},["2","1"])`, `{"2":2,"1":1}`},
		{"boxed replacer", `JSON.stringify({a:1n,b:2n,c:3n},[new String("b"),"a",{toString(){return "c";}}])`, `{"b":2,"a":1}`},
		{"inherited array toJSON", `Array.prototype.toJSON = () => "changed"; JSON.stringify([1n])`, `"changed"`},
		{"inherited bigint toJSON", `BigInt.prototype.toJSON = () => "changed"; JSON.stringify({n:3n})`, `{"n":"changed"}`},
		{"toJSON", `JSON.stringify({x:{toJSON(k){return k==="x"?9n:0n;}}})`, `{"x":9}`},
		{"spacing", `JSON.stringify({x:1n},null,2)`, "{\n  \"x\": 1\n}"},
		{"boxed primitives", `JSON.stringify([Object(3n),new Number(2),new String("x"),new Boolean(false)],["x"])`, `[3,2,"x",false]`},
		{"native raw JSON", `JSON.stringify({x:JSON.rawJSON("12345678901234567890")})`, `{"x":12345678901234567890}`},
		{"native nonfinite", `JSON.stringify([NaN,Infinity,-Infinity])`, `[null,null,null]`},
		{"unicode", `JSON.stringify(JSON.parse('{"\\ud800":"\\ud800","duck":"🦆"}'))`, `{"\ud800":"\ud800","duck":"🦆"}`},
		{"overflow exponent", `String(JSON.parse("1e400"))`, `Infinity`},
		{"huge integer", `JSON.parse("1"+"0".repeat(400)).toString().length`, `401`},
		{"boxed replacer conversion", `JSON.stringify({a:1n,b:2n},[Object.assign(new String("a"),{toString(){return "b";}})])`, `{"b":2}`},
		{"duplicate keys", `JSON.stringify(JSON.parse('{"x":9223372036854775807,"y":1,"x":2}'))`, `{"x":2,"y":1}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			vm := goja.New()
			require.NoError(t, installJSON(vm))

			value, err := vm.RunString(test.source)

			require.NoError(t, err)
			assert.Equal(t, test.expected, value.String())
		})
	}
}

func TestJSONStringifyRejectsCyclesWithArrayReplacer(t *testing.T) {
	vm := goja.New()
	require.NoError(t, installJSON(vm))

	_, err := vm.RunString(`const a={};a.a=a;JSON.stringify(a,["a"]);`)

	var exception *goja.Exception
	require.ErrorAs(t, err, &exception)
	assert.Equal(t, "TypeError", exception.Value().ToObject(vm).Get("name").String())
}

func TestStringifyJSONRejectsUnsupportedRecipeData(t *testing.T) {
	inputs := []string{
		`new Date()`, `function(){}`, `Symbol("x")`, `new Map()`, `new Set()`,
		`NaN`, `Infinity`, `-Infinity`, `new Number(1)`, `JSON.rawJSON("1")`,
		`({nested:[new Date()]})`, `({x:Symbol("x")})`, `({x:()=>1})`,
		`(()=>{const a={};a.self=a;return a;})()`,
	}
	for _, source := range inputs {
		t.Run(source, func(t *testing.T) {
			vm := goja.New()
			require.NoError(t, installJSON(vm))
			value, err := vm.RunString("(" + source + ")")
			require.NoError(t, err)

			_, err = stringifyJSON(vm, value)

			var exception *goja.Exception
			require.ErrorAs(t, err, &exception)
			assert.Equal(t, "TypeError", exception.Value().ToObject(vm).Get("name").String())
		})
	}
}

func TestStringifyJSONPreservesJSONDataAndAbsence(t *testing.T) {
	tests := []struct {
		source   string
		expected json.RawMessage
	}{
		{`undefined`, nil},
		{`null`, json.RawMessage(`null`)},
		{`({"🦆": "\ud83e\udd86"})`, json.RawMessage(`{"🦆":"🦆"}`)},
		{
			`({max:9223372036854775807n,min:-9223372036854775808n,a:[undefined,1n],missing:undefined})`,
			json.RawMessage(`{"max":9223372036854775807,"min":-9223372036854775808,"a":[null,1]}`),
		},
		{`(()=>{const shared={x:1n};return {a:shared,b:shared};})()`, json.RawMessage(`{"a":{"x":1},"b":{"x":1}}`)},
		{`Object.assign(Object.create(null),{x:1n})`, json.RawMessage(`{"x":1}`)},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			vm := goja.New()
			require.NoError(t, installJSON(vm))
			value, err := vm.RunString(test.source)
			require.NoError(t, err)

			raw, err := stringifyJSON(vm, value)

			require.NoError(t, err)
			assert.Equal(t, test.expected, raw)
		})
	}
}

func TestParseJSONPreservesAbsentData(t *testing.T) {
	vm := goja.New()
	require.NoError(t, installJSON(vm))

	value, err := parseJSON(vm, nil)

	require.NoError(t, err)
	assert.True(t, goja.IsUndefined(value))
}

func TestJSONCallbacksIgnoreOwnCallProperty(t *testing.T) {
	vm := goja.New()
	require.NoError(t, installJSON(vm))
	source := `(() => {
        function identity(key, value) { return value; }
        identity.call = null;
        return JSON.stringify(JSON.parse('{"n":9223372036854775807}', identity), identity);
    })()`

	value, err := vm.RunString(source)

	require.NoError(t, err)
	assert.Equal(t, `{"n":9223372036854775807}`, value.String())
}

func TestJSONStringifyNormalizesReplacerArrayLengthOnce(t *testing.T) {
	vm := goja.New()
	require.NoError(t, installJSON(vm))
	source := `(() => {
        let conversions = 0;
        const replacer = new Proxy(["a", "b"], {
            get(target, key) {
                return key === "length" ? {valueOf() { conversions++; return 1.5; }} : target[key];
            }
        });
        return JSON.stringify({a: 1n, b: 2n}, replacer) + "|" + conversions;
    })()`

	value, err := vm.RunString(source)

	require.NoError(t, err)
	assert.Equal(t, `{"a":1}|1`, value.String())
}

func TestStringifyJSONIgnoresInheritedToJSON(t *testing.T) {
	tests := []struct {
		name     string
		source   string
		expected json.RawMessage
	}{
		{"array", `Array.prototype.toJSON = () => "changed"; [1]`, json.RawMessage(`[1]`)},
		{"bigint", `BigInt.prototype.toJSON = () => "changed"; ({n: 3n})`, json.RawMessage(`{"n":3}`)},
		{"raw nonfinite", `Array.prototype.toJSON = () => JSON.rawJSON("1e400"); [1]`, json.RawMessage(`[1]`)},
		{"invalid object", `BigInt.prototype.toJSON = () => new Date(); 3n`, json.RawMessage(`3`)},
		{
			"getter installs hooks",
			`({get n() {
                Array.prototype.toJSON = () => JSON.rawJSON("1e400");
                BigInt.prototype.toJSON = () => "changed";
                Object.prototype.toJSON = () => "changed";
                return [3n];
            }})`,
			json.RawMessage(`{"n":[3]}`),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			vm := goja.New()
			require.NoError(t, installJSON(vm))
			value, err := vm.RunString(test.source)
			require.NoError(t, err)

			raw, err := stringifyJSON(vm, value)

			require.NoError(t, err)
			assert.Equal(t, test.expected, raw)
		})
	}
}

func TestParseJSONRejectsInvalidUnicode(t *testing.T) {
	inputs := []json.RawMessage{json.RawMessage(`"\ud800"`), json.RawMessage(`{"\udfff":1}`), {'"', 0xff, '"'}}
	for _, input := range inputs {
		t.Run(string(input), func(t *testing.T) {
			vm := goja.New()
			require.NoError(t, installJSON(vm))

			_, err := parseJSON(vm, input)

			require.ErrorContains(t, err, "Unicode")
		})
	}
}

func TestStringifyJSONRejectsInvalidUnicode(t *testing.T) {
	inputs := []string{`"\ud800"`, `({"\udfff": 1})`, `({nested: ["\ud800"]})`}
	for _, source := range inputs {
		t.Run(source, func(t *testing.T) {
			vm := goja.New()
			require.NoError(t, installJSON(vm))
			value, err := vm.RunString(source)
			require.NoError(t, err)

			_, err = stringifyJSON(vm, value)

			require.ErrorContains(t, err, "Unicode")
		})
	}
}
