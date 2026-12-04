package domain_test

import (
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCapabilityIDRejectsInvalidNames(t *testing.T) {
	names := []string{
		"",
		" two",
		"two words",
		"two\twords",
		"two\nwords",
		"two\u00a0words",
		"-name",
		"name=value",
		"action:refresh",
		"odśwież",
		"refresh/path",
		"refresh$",
		string([]byte{
			0xff,
		}),
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			id, err := domain.NewCapabilityID(domain.ActionKind, name)

			var problem *domain.CapabilityError
			require.ErrorAs(t, err, &problem)
			assert.Equal(t, domain.InvalidCapabilityID, problem.Code)
			assert.Equal(t, "name", problem.Field)
			assert.Equal(t, name, problem.Name)
			assert.Equal(t, domain.ActionKind, problem.Kind)
			assert.Equal(t, domain.CapabilityID{}, id)
		})
	}
}

func TestActionIDPreservesAllowedNames(t *testing.T) {
	names := []string{"refresh", "Refresh_2.view-now", ".refresh", "_refresh", "123"}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			id, err := domain.NewCapabilityID(domain.ActionKind, name)

			require.NoError(t, err)
			assert.Equal(t, name, id.Name())
			assert.Equal(t, domain.ActionKind, id.Kind())
		})
	}
}

func TestCapabilityIDRejectsUnsupportedKinds(t *testing.T) {
	kinds := []domain.CapabilityKind{
		"",
		"plugin",
		"Action",
	}
	for _, kind := range kinds {
		t.Run(string(kind), func(t *testing.T) {
			id, err := domain.NewCapabilityID(kind, "refresh")

			var problem *domain.CapabilityError
			require.ErrorAs(t, err, &problem)
			assert.Equal(t, domain.InvalidCapabilityID, problem.Code)
			assert.Equal(t, "kind", problem.Field)
			assert.Equal(t, kind, problem.Kind)
			assert.Equal(t, domain.CapabilityID{}, id)
		})
	}
}

func TestCapabilityIDPreservesLiteralNames(t *testing.T) {
	names := []string{
		"refresh",
		"Refresh",
		"app.refresh",
		"action:refresh",
		"odśwież",
		"two-words",
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			id, err := domain.NewCapabilityID(domain.RecipeKind, name)

			require.NoError(t, err)
			assert.Equal(t, name, id.Name())
			assert.Equal(t, domain.RecipeKind, id.Kind())
		})
	}
}

func TestCapabilityPreservesRecipeMetadataWithoutExecutor(t *testing.T) {
	id := capabilityID(t, domain.RecipeKind, "refresh")
	parameters := []domain.Parameter{
		parameter(t, domain.ParameterSpec{
			Name: "title",
			Kind: domain.StringKind,
		}),
	}
	spec := domain.CapabilitySpec{
		ID:          id,
		Description: "Refresh the screen",
		Parameters:  parameters,
		Source:      "recipe declarations: local",
	}

	definition, err := domain.NewCapability(spec)

	require.NoError(t, err)
	assert.Equal(t, id, definition.ID())
	assert.Equal(t, spec.Description, definition.Description())
	assert.Equal(t, spec.Source, definition.Source())
	assert.Equal(t, parameters, definition.Parameters())
}

func TestCapabilityRejectsInvalidDeclarationFields(t *testing.T) {
	id := capabilityID(t, domain.ActionKind, "refresh")
	cases := []struct {
		name  string
		spec  domain.CapabilitySpec
		field string
		code  domain.CapabilityErrorCode
	}{
		{
			"identity not constructed",
			domain.CapabilitySpec{
				Source: "app",
			},
			"id",
			domain.InvalidCapabilityID,
		},
		{
			"description encoding",
			domain.CapabilitySpec{
				ID:     id,
				Source: "app",
				Description: string([]byte{
					0xff,
				}),
			},
			"description",
			domain.InvalidCapabilityDefinition,
		},
		{
			"empty source",
			domain.CapabilitySpec{
				ID: id,
			},
			"source",
			domain.InvalidCapabilityDefinition,
		},
		{
			"source encoding",
			domain.CapabilitySpec{
				ID: id,
				Source: string([]byte{
					0xff,
				}),
			},
			"source",
			domain.InvalidCapabilityDefinition,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			definition, err := domain.NewCapability(tc.spec)

			var problem *domain.CapabilityError
			require.ErrorAs(t, err, &problem)
			assert.Equal(t, tc.code, problem.Code)
			assert.Equal(t, tc.field, problem.Field)
			assert.Equal(t, tc.spec.ID, problem.ID)
			assert.Equal(t, domain.Capability{}, definition)
		})
	}
}

func TestCapabilityRejectsUnconstructedParameter(t *testing.T) {
	id := capabilityID(t, domain.ActionKind, "refresh")
	spec := domain.CapabilitySpec{
		ID:     id,
		Source: "app",
		Parameters: []domain.Parameter{
			{},
		},
	}

	definition, err := domain.NewCapability(spec)

	var problem *domain.CapabilityError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, domain.InvalidCapabilityParameter, problem.Code)
	assert.Equal(t, id, problem.ID)
	assert.Equal(t, "parameters", problem.Field)
	assert.Equal(t, domain.Capability{}, definition)
}

func TestCapabilityRejectsDuplicateParameterNames(t *testing.T) {
	id := capabilityID(t, domain.ActionKind, "refresh")
	title := parameter(t, domain.ParameterSpec{
		Name: "title",
		Kind: domain.StringKind,
	})
	anotherTitle := parameter(t, domain.ParameterSpec{
		Name: "title",
		Kind: domain.BoolKind,
	})
	spec := domain.CapabilitySpec{
		ID:     id,
		Source: "app",
		Parameters: []domain.Parameter{
			title,
			anotherTitle,
		},
	}

	definition, err := domain.NewCapability(spec)

	var problem *domain.CapabilityError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, domain.DuplicateCapabilityParameter, problem.Code)
	assert.Equal(t, id, problem.ID)
	assert.Equal(t, "parameters", problem.Field)
	assert.Equal(t, "title", problem.Parameter)
	assert.Equal(t, domain.Capability{}, definition)
}

func TestCapabilityOwnsItsParameterSlice(t *testing.T) {
	title := parameter(t, domain.ParameterSpec{
		Name: "title",
		Kind: domain.StringKind,
	})
	parameters := []domain.Parameter{
		title,
	}
	spec := domain.CapabilitySpec{
		ID:         capabilityID(t, domain.ActionKind, "refresh"),
		Source:     "app",
		Parameters: parameters,
	}
	definition := capability(t, spec)
	returned := definition.Parameters()

	parameters[0] = domain.Parameter{}
	returned[0] = domain.Parameter{}
	spec.Description, spec.Source = "changed", "changed"

	assert.Equal(t, []domain.Parameter{
		title,
	}, definition.Parameters())
	assert.Equal(t, "", definition.Description())
	assert.Equal(t, "app", definition.Source())
}

func TestRejectedIdentityCannotEnterDefinitionThroughError(t *testing.T) {
	_, err := domain.NewCapabilityID("plugin", "refresh")
	var rejected *domain.CapabilityError
	require.ErrorAs(t, err, &rejected)

	definition, err := domain.NewCapability(domain.CapabilitySpec{
		ID:     rejected.ID,
		Source: "app",
	})

	var problem *domain.CapabilityError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, domain.InvalidCapabilityID, problem.Code)
	assert.Equal(t, domain.Capability{}, definition)
}
