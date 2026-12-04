package protocol_test

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/protocol"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDescribeRequestAgreesWithKotlinFixture(t *testing.T) {
	fixture, err := os.ReadFile("../../../test-data/protocol/requests/describe.json")
	require.NoError(t, err)
	var expected map[string]string
	require.NoError(t, json.Unmarshal(fixture, &expected))

	request := protocol.DescribeRequest()

	assert.Equal(t, byte('\n'), request[len(request)-1])
	var actual map[string]string
	require.NoError(t, json.Unmarshal(request, &actual))
	assert.Equal(t, expected, actual)
}

func TestHelloAgreesWithKotlinFixtures(t *testing.T) {

	fixtures := []struct {
		name    string
		version string
	}{
		{name: "hello.json", version: "1.0"},
		{name: "hello-without-version.json", version: ""},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			data, err := os.ReadFile("../../../test-data/protocol/frames/" + fixture.name)
			require.NoError(t, err)

			version, err := protocol.DecodeHello(data, "com.duckduckgo.quack.sample")

			require.NoError(t, err)
			assert.Equal(t, fixture.version, version)
		})
	}
}

func TestHelloRejectsMalformedAndIncompatibleFrames(t *testing.T) {
	cases := []struct {
		name  string
		frame string
		field string
	}{
		{
			"missing hello",
			`{}`,
			"hello",
		},
		{
			"null hello",
			`{"hello":null}`,
			"hello",
		},
		{
			"missing protocol",
			`{"hello":{"app":{"package":"sample"}}}`,
			"hello.protocol",
		},
		{
			"unknown protocol",
			`{"hello":{"protocol":2,"app":{"package":"sample"}}}`,
			"supports protocol 1",
		},
		{
			"string protocol",
			`{"hello":{"protocol":"1","app":{"package":"sample"}}}`,
			"hello.protocol",
		},
		{
			"null protocol",
			`{"hello":{"protocol":null,"app":{"package":"sample"}}}`,
			"hello.protocol",
		},
		{
			"wrong package",
			`{"hello":{"protocol":1,"app":{"package":"other"}}}`,
			"expected selected app",
		},
		{
			"wrong version type",
			`{"hello":{"protocol":1,"app":{"package":"sample","version":1}}}`,
			"hello.app.version",
		},
		{
			"null package",
			`{"hello":{"protocol":1,"app":{"package":null}}}`,
			"hello.app.package",
		},
		{
			"trailing frame",
			`{"hello":{}} {}`,
			"hello frame",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			version, err := protocol.DecodeHello([]byte(tc.frame), "sample")

			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.field)
			assert.Empty(t, version)
		})
	}
}

func TestCatalogAgreesWithKotlinFixture(t *testing.T) {
	data, err := os.ReadFile("../../../test-data/protocol/frames/actions-result.json")
	require.NoError(t, err)
	one, err := domain.IntValue(1)
	require.NoError(t, err)
	zero, err := domain.IntValue(0)
	require.NoError(t, err)
	ratio, err := domain.DoubleValue(0.5)
	require.NoError(t, err)
	dark, err := domain.StringValue("dark")
	require.NoError(t, err)
	empty, err := domain.StringValue("")
	require.NoError(t, err)
	tags, err := domain.StringListValue([]string{
		"a",
		"b",
	})
	require.NoError(t, err)
	emptyTags, err := domain.StringListValue([]string{})
	require.NoError(t, err)
	declarations := []struct {
		name        string
		description string
		parameters  []domain.ParameterSpec
	}{
		{
			"app.greet",
			"Say hello",
			[]domain.ParameterSpec{
				{
					Name:        "name",
					Kind:        domain.StringKind,
					Required:    true,
					Description: "Who to greet",
					Hints: []string{
						"Alice",
						"Bob",
					},
					Environment: "QUACK_NAME",
				},
				{
					Name:        "times",
					Kind:        domain.IntKind,
					Default:     one,
					Environment: "QUACK_TIMES",
				},
			},
		},
		{
			"app.params",
			"",
			[]domain.ParameterSpec{
				{
					Name: "text",
					Kind: domain.StringKind,
				},
				{
					Name:    "size",
					Kind:    domain.LongKind,
					Default: domain.LongValue(math.MaxInt64),
				},
				{
					Name:    "ratio",
					Kind:    domain.DoubleKind,
					Default: ratio,
				},
				{
					Name:    "flag",
					Kind:    domain.BoolKind,
					Default: domain.BoolValue(false),
				},
				{
					Name: "theme",
					Kind: domain.EnumKind,
					Choices: []string{
						"light",
						"dark",
					},
					Default: dark,
				},
				{
					Name:    "tag",
					Kind:    domain.StringListKind,
					Default: tags,
				},
				{
					Name:    "zero",
					Kind:    domain.IntKind,
					Default: zero,
				},
				{
					Name:    "empty",
					Kind:    domain.StringKind,
					Default: empty,
				},
				{
					Name:    "empty_tags",
					Kind:    domain.StringListKind,
					Default: emptyTags,
				},
			},
		},
		{
			"account.delete",
			"Delete the account",
			nil,
		},
	}
	var expected []domain.Capability
	for _, declaration := range declarations {
		id, err := domain.NewCapabilityID(domain.ActionKind, declaration.name)
		require.NoError(t, err)
		parameters := make([]domain.Parameter, 0, len(declaration.parameters))
		for _, spec := range declaration.parameters {
			parameter, err := domain.NewParameter(spec)
			require.NoError(t, err)
			parameters = append(parameters, parameter)
		}
		capability, err := domain.NewCapability(domain.CapabilitySpec{
			ID:          id,
			Description: declaration.description,
			Parameters:  parameters,
			Source:      "sample",
		})
		require.NoError(t, err)
		expected = append(expected, capability)
	}

	catalog, err := protocol.DecodeCatalog(data, "sample")

	require.NoError(t, err)
	assert.Equal(t, expected, catalog.All())
}

func TestCatalogPreservesLongMinimumAndNegativeZero(t *testing.T) {
	data := []byte(
		`{"result":{"capabilities":[{"kind":"action","id":"app.numbers","description":"","params":[{"name":"minimum","type":"long","description":"","required":false,"default":-9223372036854775808},{"name":"negative_zero","type":"double","description":"","required":false,"default":-0.0}]}]}}`,
	)

	catalog, err := protocol.DecodeCatalog(data, "sample")

	require.NoError(t, err)
	parameters := catalog.All()[0].Parameters()
	minimum, ok := parameters[0].Default().AsLong()
	assert.True(t, ok)
	assert.Equal(t, int64(math.MinInt64), minimum)
	negativeZero, ok := parameters[1].Default().AsDouble()
	assert.True(t, ok)
	assert.True(t, math.Signbit(negativeZero))
}

func TestCatalogRejectsMalformedDefinitionsWithoutPartialCatalog(t *testing.T) {
	valid := `{"kind":"action","id":"app.valid","description":"","params":[]}`
	cases := []struct {
		name        string
		declaration string
		field       string
	}{
		{
			"unsupported kind",
			`{"kind":"recipe","id":"app.bad","description":"","params":[]}`,
			".kind",
		},
		{
			"invalid identity",
			`{"kind":"action","id":"bad name","description":"","params":[]}`,
			".id",
		},
		{
			"null parameters",
			`{"kind":"action","id":"app.bad","description":"","params":null}`,
			".params",
		},
		{
			"missing parameters",
			`{"kind":"action","id":"app.bad","description":""}`,
			".params",
		},
		{
			"duplicate action",
			valid,
			"duplicate_catalog_capability",
		},
		{
			"null action",
			`null`,
			"result.capabilities[1]",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			frame := []byte(`{"result":{"capabilities":[` + valid + `,` + tc.declaration + `]}}`)

			catalog, err := protocol.DecodeCatalog(frame, "sample")

			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.field)
			assert.Empty(t, catalog.All())
		})
	}
}

func TestCatalogRejectsMalformedParameters(t *testing.T) {
	cases := []struct {
		name      string
		parameter string
		field     string
	}{
		{
			"unsupported type",
			`{"name":"bad","type":"object","description":"","required":false}`,
			".type",
		},
		{
			"domain boolean spelling",
			`{"name":"bad","type":"bool","description":"","required":false}`,
			".type",
		},
		{
			"null default",
			`{"name":"bad","type":"string","description":"","required":false,"default":null}`,
			".default",
		},
		{
			"wrong default type",
			`{"name":"bad","type":"boolean","description":"","required":false,"default":"false"}`,
			".default",
		},
		{
			"out of range long",
			`{"name":"bad","type":"long","description":"","required":false,"default":9223372036854775808}`,
			".default",
		},
		{
			"fractional integer",
			`{"name":"bad","type":"int","description":"","required":false,"default":1.0}`,
			".default",
		},
		{
			"null list item",
			`{"name":"bad","type":"string_list","description":"","required":false,"default":[null]}`,
			".default",
		},
		{
			"mixed list",
			`{"name":"bad","type":"string_list","description":"","required":false,"default":["ok",1]}`,
			".default",
		},
		{
			"wrong required type",
			`{"name":"bad","type":"string","description":"","required":"false"}`,
			".required",
		},
		{
			"missing presence",
			`{"name":"bad","type":"string","description":""}`,
			".required",
		},
		{
			"null hints",
			`{"name":"bad","type":"string","description":"","required":false,"hints":null}`,
			".hints",
		},
		{
			"invalid environment",
			`{"name":"bad","type":"string","description":"","required":false,"env":"bad name"}`,
			"environment",
		},
		{
			"enum without choices",
			`{"name":"bad","type":"enum","description":"","required":false}`,
			"choices",
		},
		{
			"enum invalid default",
			`{"name":"bad","type":"enum","description":"","required":false,"choices":["ok"],"default":"other"}`,
			"default",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			frame := []byte(
				`{"result":{"capabilities":[{"kind":"action","id":"app.bad","description":"","params":[` + tc.parameter + `]}]}}`,
			)

			catalog, err := protocol.DecodeCatalog(frame, "sample")

			require.Error(t, err)
			assert.Contains(t, err.Error(), `action "app.bad"`)
			assert.Contains(t, err.Error(), `parameter "bad"`)
			assert.Contains(t, err.Error(), tc.field)
			assert.Empty(t, catalog.All())
		})
	}
}

func TestCatalogRetainsDomainDefinitionProblem(t *testing.T) {
	frame := []byte(
		`{"result":{"capabilities":[{"kind":"action","id":"app.bad","description":"","params":[{"name":"theme","type":"enum","description":"","required":false}]}]}}`,
	)

	catalog, err := protocol.DecodeCatalog(frame, "sample")

	var problem *domain.ValidationError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, domain.InvalidDefinitionCategory, problem.Category)
	assert.Equal(t, "theme", problem.Parameter)
	assert.Equal(t, "choices", problem.Field)
	assert.Empty(t, catalog.All())
}

func TestCatalogRejectsInvalidResponseShapes(t *testing.T) {
	cases := []struct {
		frame string
		field string
	}{
		{
			`null`,
			"catalog frame",
		},
		{
			`[]`,
			"catalog frame",
		},
		{
			`{}`,
			"result",
		},
		{
			`{"result":null}`,
			"result",
		},
		{
			`{"result":{}}`,
			"result.capabilities",
		},
		{
			`{"result":{"capabilities":null}}`,
			"result.capabilities",
		},
		{
			`{"result":{"capabilities":{}}}`,
			"result.capabilities",
		},
	}
	for _, tc := range cases {
		t.Run(tc.frame, func(t *testing.T) {
			catalog, err := protocol.DecodeCatalog([]byte(tc.frame), "sample")

			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.field)
			assert.Empty(t, catalog.All())
		})
	}
}

func TestCatalogAcceptsEmptyCapabilityList(t *testing.T) {
	frame := []byte(`{"result":{"capabilities":[]}}`)

	catalog, err := protocol.DecodeCatalog(frame, "sample")

	require.NoError(t, err)
	assert.Empty(t, catalog.All())
}

func TestCatalogRejectsUnpairedUnicodeSurrogates(t *testing.T) {
	messages := []string{
		`{"result":{"capabilities":[{"id":"broken\ud800","kind":"action","description":"","params":[]}]}}`,
		`{"result":{"capabilities":[{"id":"inspect","kind":"action","description":"broken\udc00","params":[]}]}}`,
		`{"result":{"capabilities":[{"id":"inspect","kind":"action","description":"","params":[{"name":"title","type":"string","description":"","required":false,"default":"\ud800x"}]}]}}`,
	}
	names := []string{
		"action identity",
		"description",
		"string default",
	}
	for i, message := range messages {
		t.Run(names[i], func(t *testing.T) {
			catalog, err := protocol.DecodeCatalog([]byte(message), "com.example.app")

			require.ErrorContains(t, err, "surrogate")
			assert.Empty(t, catalog.All())
		})
	}
}

func TestCatalogPreservesUnicodePairsAndLiteralReplacementCharacter(t *testing.T) {
	message := `{"result":{"capabilities":[{"id":"inspect","kind":"action","description":"\ud83d\ude00\ufffd \\ud800 is literal text","params":[]}]}}`

	catalog, err := protocol.DecodeCatalog([]byte(message), "com.example.app")

	require.NoError(t, err)
	require.Len(t, catalog.All(), 1)
	assert.Equal(t, "inspect", catalog.All()[0].ID().Name())
	assert.Equal(t, `😀� \ud800 is literal text`, catalog.All()[0].Description())
}
