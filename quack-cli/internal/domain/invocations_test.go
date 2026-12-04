package domain_test

import (
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPreparedInvocationKeepsSelectedSerialAndArgumentProvenance(t *testing.T) {
	action := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.ActionKind, "inspect"),
		Source: "example",
		Parameters: []domain.Parameter{
			parameter(t, domain.ParameterSpec{
				Name: "tags",
				Kind: domain.StringListKind,
			}),
			parameter(t, domain.ParameterSpec{
				Name:        "title",
				Kind:        domain.StringKind,
				Environment: "TITLE",
			}),
			parameter(t, domain.ParameterSpec{
				Name: "optional",
				Kind: domain.StringKind,
			}),
		},
	})
	env := map[string]string{
		"DEVICE_SERIAL": "another-phone",
		"TITLE":         "example",
	}
	request := domain.Invocation{
		Name: "inspect",
		Inputs: map[string]domain.Input{
			"tags": domain.TextInput(`["${DEVICE_SERIAL}"]`),
		},
	}
	prepared, err := domain.NewPreparedInvocation(domain.Target{
		Serial:  "phone",
		Package: "com.example.app",
	}, action, request.Inputs, domain.ArgumentContext{
		Environment: env,
		TargetVariables: map[string]string{
			"DEVICE_SERIAL": "phone",
		},
	})
	require.NoError(t, err)

	env["TITLE"] = "changed"
	delete(request.Inputs, "tags")
	view := prepared.Arguments()
	list, ok := view["tags"].Value.AsStringList()
	require.True(t, ok)
	list[0] = "changed"
	delete(view, "optional")

	assert.True(t, prepared.Valid())
	assert.Equal(t, domain.Target{
		Serial:  "phone",
		Package: "com.example.app",
	}, prepared.Target())
	assert.Equal(t, "inspect", prepared.Capability().ID().Name())
	args := prepared.Arguments()
	require.Len(t, args, 3)
	assert.Equal(t, domain.ExplicitSource, args["tags"].Source)
	assert.True(t, args["tags"].EnvironmentDerived)
	tags, ok := args["tags"].Value.AsStringList()
	assert.True(t, ok)
	assert.Equal(t, []string{
		"phone",
	}, tags)
	assert.Equal(t, domain.EnvironmentSource, args["title"].Source)
	assert.True(t, args["title"].EnvironmentDerived)
	title, ok := args["title"].Value.AsString()
	assert.True(t, ok)
	assert.Equal(t, "example", title)
	assert.Equal(t, domain.ResolvedArgument{
		Source: domain.AbsentSource,
	}, args["optional"])
}

func TestPreparedInvocationRejectsInvalidTargetOrAction(t *testing.T) {
	action := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.ActionKind, "inspect"),
		Source: "example",
	})
	target := domain.Target{
		Serial:  "phone",
		Package: "example app",
	}
	cases := []struct {
		name   string
		target domain.Target
		action domain.Capability
		field  string
	}{
		{
			"zero target",
			domain.Target{},
			action,
			"target.serial",
		},
		{
			"missing package",
			domain.Target{
				Serial: "phone",
			},
			action,
			"target.package",
		},
		{
			"invalid serial text",
			domain.Target{
				Serial:  "\xff",
				Package: "app",
			},
			action,
			"target.serial",
		},
		{
			"invalid package text",
			domain.Target{
				Serial:  "phone",
				Package: "\xff",
			},
			action,
			"target.package",
		},
		{
			"zero capability",
			target,
			domain.Capability{},
			"capability",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prepared, err := domain.NewPreparedInvocation(tc.target, tc.action, nil, domain.ArgumentContext{})

			assertValidationError(t, err, domain.InvalidValueCategory, "", tc.field)
			assert.Equal(t, domain.PreparedInvocation{}, prepared)
		})
	}
}

func TestPreparedInvocationAcceptsOpaqueTargetIdentityAndNoArguments(t *testing.T) {
	action := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.ActionKind, "inspect"),
		Source: "example",
	})
	target := domain.Target{
		Serial:  "device identity",
		Package: "app identity",
	}

	prepared, err := domain.NewPreparedInvocation(target, action, nil, domain.ArgumentContext{})

	require.NoError(t, err)
	assert.True(t, prepared.Valid())
	assert.Equal(t, target, prepared.Target())
	assert.Empty(t, prepared.Arguments())
	assert.False(t, domain.PreparedInvocation{}.Valid())
}

func TestPreparedInvocationRetainsArgumentProblems(t *testing.T) {
	action := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.ActionKind, "inspect"),
		Source: "example",
		Parameters: []domain.Parameter{
			parameter(t, domain.ParameterSpec{
				Name:     "title",
				Kind:     domain.StringKind,
				Required: true,
			}),
		},
	})
	target := domain.Target{
		Serial:  "phone",
		Package: "app",
	}
	cases := []struct {
		name     string
		inputs   map[string]domain.Input
		problems []domain.ArgumentProblem
	}{
		{
			"unresolved required input",
			nil,
			[]domain.ArgumentProblem{
				{
					Category:  domain.MissingValueCategory,
					Parameter: "title",
					Field:     "value",
					Source:    domain.AbsentSource,
				},
			},
		},
		{
			"unknown input",
			map[string]domain.Input{
				"title":   domain.LiteralInput("example"),
				"unknown": domain.LiteralInput("private"),
			},
			[]domain.ArgumentProblem{
				{
					Category:  domain.UnknownArgumentCategory,
					Parameter: "unknown",
					Field:     "argument",
				},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prepared, err := domain.NewPreparedInvocation(target, action, tc.inputs, domain.ArgumentContext{})

			var problem *domain.ArgumentError
			require.ErrorAs(t, err, &problem)
			assert.Equal(t, target, problem.Target)
			assert.Equal(t, action.ID(), problem.Capability)
			assert.Equal(t, tc.problems, problem.Problems)
			assert.Equal(t, domain.PreparedInvocation{}, prepared)
			assert.NotContains(t, err.Error(), "private")
		})
	}
}

func TestPreparedInvocationAcceptsRecipeWithResolvedArguments(t *testing.T) {
	recipe := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.RecipeKind, "inspect"),
		Source: "recipes.ts",
		Parameters: []domain.Parameter{
			parameter(t, domain.ParameterSpec{
				Name:     "count",
				Kind:     domain.LongKind,
				Required: true,
			}),
		},
	})
	target := domain.Target{
		Serial:  "phone",
		Package: "app",
	}

	prepared, err := domain.NewPreparedInvocation(target, recipe, map[string]domain.Input{
		"count": domain.LiteralInput(int64(9223372036854775807)),
	}, domain.ArgumentContext{})

	require.NoError(t, err)
	assert.Equal(t, recipe.ID(), prepared.Capability().ID())
	count, ok := prepared.Arguments()["count"].Value.AsLong()
	assert.True(t, ok)
	assert.Equal(t, int64(9223372036854775807), count)
}
