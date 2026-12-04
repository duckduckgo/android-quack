package domain_test

import (
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalogRejectsDuplicateIdentityWithBothSources(t *testing.T) {
	id := capabilityID(t, domain.RecipeKind, "refresh")
	first := capability(t, domain.CapabilitySpec{
		ID:     id,
		Source: "project recipes",
	})
	second := capability(t, domain.CapabilitySpec{
		ID:     id,
		Source: "user recipes",
	})

	result, err := domain.NewCatalog([]domain.Capability{
		first,
		second,
	})

	var problem *domain.CatalogError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, domain.DuplicateCatalogCapability, problem.Code)
	assert.Equal(t, id, problem.ID)
	assert.Equal(t, []string{
		"project recipes",
		"user recipes",
	}, problem.Sources)
	assert.Empty(t, result.All())
	assert.Contains(t, err.Error(), "project recipes")
	assert.Contains(t, err.Error(), "user recipes")
}

func TestCatalogRejectsDuplicateEvenWithSameSourceLabel(t *testing.T) {
	definition := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.ActionKind, "refresh"),
		Source: "app",
	})

	_, err := domain.NewCatalog([]domain.Capability{
		definition,
		definition,
	})

	var problem *domain.CatalogError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, domain.DuplicateCatalogCapability, problem.Code)
	assert.Equal(t, []string{
		"app",
		"app",
	}, problem.Sources)
}

func TestCatalogRejectsUnconstructedCapabilityWithoutPartialDefinitions(t *testing.T) {
	first := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.ActionKind, "refresh"),
		Source: "app",
	})

	result, err := domain.NewCatalog([]domain.Capability{
		first,
		{},
	})

	var problem *domain.CatalogError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, domain.InvalidCatalogCapability, problem.Code)
	assert.Equal(t, "capabilities", problem.Field)
	assert.Empty(t, result.All())
}

func TestCatalogNameCollisionRequiresKindInDeclarationOrder(t *testing.T) {
	recipe := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.RecipeKind, "refresh"),
		Source: "recipes",
	})
	action := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.ActionKind, "refresh"),
		Source: "app",
	})
	definitions := []domain.Capability{
		recipe,
		action,
	}
	result := catalog(t, definitions)

	found, err := result.Lookup("refresh", "")

	var problem *domain.CatalogError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, domain.AmbiguousCatalogCapability, problem.Code)
	assert.Equal(t, "refresh", problem.Name)
	assert.Equal(t, domain.CapabilityKind(""), problem.Kind)
	assert.Equal(t, []domain.CapabilityID{
		recipe.ID(),
		action.ID(),
	}, problem.Candidates)
	assert.Equal(t, domain.Capability{}, found)
	assert.Equal(t, definitions, result.All())
}

func TestCatalogQualifiedLookupSelectsEachKind(t *testing.T) {
	action := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.ActionKind, "refresh"),
		Source: "app",
	})
	recipe := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.RecipeKind, "refresh"),
		Source: "recipes",
	})
	result := catalog(t, []domain.Capability{
		action,
		recipe,
	})
	cases := []struct {
		kind     domain.CapabilityKind
		expected domain.Capability
	}{
		{
			domain.ActionKind,
			action,
		},
		{
			domain.RecipeKind,
			recipe,
		},
	}
	for _, tc := range cases {
		t.Run(string(tc.kind), func(t *testing.T) {
			found, err := result.Lookup("refresh", tc.kind)

			require.NoError(t, err)
			assert.Equal(t, tc.expected, found)
		})
	}
}

func TestCatalogUnqualifiedLookupSelectsUniqueLiteralName(t *testing.T) {
	definition := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.RecipeKind, "action:Refresh.view"),
		Source: "recipes",
	})
	result := catalog(t, []domain.Capability{
		definition,
	})

	found, err := result.Lookup("action:Refresh.view", "")

	require.NoError(t, err)
	assert.Equal(t, definition, found)
}

func TestCatalogMissingLookupPreservesExactRequest(t *testing.T) {
	definition := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.ActionKind, "refresh"),
		Source: "app",
	})
	result := catalog(t, []domain.Capability{
		definition,
	})
	cases := []struct {
		name string
		kind domain.CapabilityKind
	}{
		{
			"missing",
			"",
		},
		{
			"Refresh",
			"",
		},
		{
			"refresh",
			domain.RecipeKind,
		},
		{
			"action:refresh",
			"",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name+string(tc.kind), func(t *testing.T) {
			found, err := result.Lookup(tc.name, tc.kind)

			var problem *domain.CatalogError
			require.ErrorAs(t, err, &problem)
			assert.Equal(t, domain.MissingCatalogCapability, problem.Code)
			assert.Equal(t, tc.name, problem.Name)
			assert.Equal(t, tc.kind, problem.Kind)
			assert.Empty(t, problem.Candidates)
			assert.Equal(t, domain.Capability{}, found)
		})
	}
}

func TestCatalogRejectsInvalidActionLookupName(t *testing.T) {
	var result domain.Catalog

	found, err := result.Lookup("action:refresh", domain.ActionKind)

	var problem *domain.CatalogError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, domain.InvalidCatalogLookup, problem.Code)
	assert.Equal(t, "name", problem.Field)
	assert.Equal(t, "action:refresh", problem.Name)
	assert.Equal(t, domain.ActionKind, problem.Kind)
	assert.Equal(t, domain.Capability{}, found)
}

func TestCatalogRejectsInvalidLookupRequest(t *testing.T) {
	var result domain.Catalog
	cases := []struct {
		name  string
		kind  domain.CapabilityKind
		field string
	}{
		{
			"",
			"",
			"name",
		},
		{
			"has space",
			"",
			"name",
		},
		{
			"-refresh",
			"",
			"name",
		},
		{
			"a=b",
			"",
			"name",
		},
		{
			string([]byte{
				0xff,
			}),
			"",
			"name",
		},
		{
			"refresh",
			"plugin",
			"kind",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name+string(tc.kind), func(t *testing.T) {
			found, err := result.Lookup(tc.name, tc.kind)

			var problem *domain.CatalogError
			require.ErrorAs(t, err, &problem)
			assert.Equal(t, domain.InvalidCatalogLookup, problem.Code)
			assert.Equal(t, tc.name, problem.Name)
			assert.Equal(t, tc.kind, problem.Kind)
			assert.Equal(t, tc.field, problem.Field)
			assert.Equal(t, domain.Capability{}, found)
		})
	}
}

func TestEmptyCatalogLiteralReportsMissing(t *testing.T) {
	var result domain.Catalog

	found, err := result.Lookup("refresh", "")

	var problem *domain.CatalogError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, domain.MissingCatalogCapability, problem.Code)
	assert.Equal(t, "refresh", problem.Name)
	assert.Empty(t, result.All())
	assert.Equal(t, domain.Capability{}, found)
}

func TestEmptyCatalogConstructionSucceeds(t *testing.T) {
	result, err := domain.NewCatalog(nil)

	require.NoError(t, err)
	assert.Empty(t, result.All())
}

func TestCatalogOwnsDefinitionAndReturnedSlices(t *testing.T) {
	definition := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.ActionKind, "refresh"),
		Source: "app",
	})
	definitions := []domain.Capability{
		definition,
	}
	result := catalog(t, definitions)
	returned := result.All()

	definitions[0] = domain.Capability{}
	returned[0] = domain.Capability{}
	found, err := result.Lookup("refresh", "")

	require.NoError(t, err)
	assert.Equal(t, []domain.Capability{
		definition,
	}, result.All())
	assert.Equal(t, definition, found)
}

func TestCatalogAmbiguityErrorOwnsCandidates(t *testing.T) {
	action := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.ActionKind, "refresh"),
		Source: "app",
	})
	recipe := capability(t, domain.CapabilitySpec{
		ID:     capabilityID(t, domain.RecipeKind, "refresh"),
		Source: "recipes",
	})
	result := catalog(t, []domain.Capability{
		action,
		recipe,
	})
	_, err := result.Lookup("refresh", "")
	var first *domain.CatalogError
	require.ErrorAs(t, err, &first)

	first.Candidates[0] = domain.CapabilityID{}
	_, err = result.Lookup("refresh", "")

	var next *domain.CatalogError
	require.ErrorAs(t, err, &next)
	assert.Equal(t, []domain.CapabilityID{
		action.ID(),
		recipe.ID(),
	}, next.Candidates)
}

func TestCatalogParametersSupplyPresentationAndArgumentResolution(t *testing.T) {
	parameters := []domain.Parameter{
		parameter(t, domain.ParameterSpec{
			Name:        "title",
			Description: "Screen title",
			Kind:        domain.StringKind,
			Required:    true,
			Hints: []string{
				"Home",
			},
		}),
		parameter(t, domain.ParameterSpec{
			Name:    "revision",
			Kind:    domain.LongKind,
			Default: longValue(t, 9223372036854775807),
		}),
	}
	definition := capability(t, domain.CapabilitySpec{
		ID:         capabilityID(t, domain.RecipeKind, "refresh"),
		Source:     "recipes",
		Parameters: parameters,
	})
	result := catalog(t, []domain.Capability{
		definition,
	})
	found, err := result.Lookup("refresh", domain.RecipeKind)
	require.NoError(t, err)
	expected := map[string]domain.ResolvedArgument{
		"title": {
			Value:  stringValue(t, ""),
			Source: domain.ExplicitSource,
		},
		"revision": {
			Value:  longValue(t, 9223372036854775807),
			Source: domain.DefaultSource,
		},
	}

	resolved, problems := domain.ResolveArguments(found.Parameters(), map[string]domain.Input{
		"title": domain.TextInput(""),
	}, domain.ArgumentContext{})

	assert.Empty(t, problems)
	assert.Equal(t, expected, resolved)
	assert.Equal(t, parameters, found.Parameters())
	assert.Equal(t, "Screen title", found.Parameters()[0].Description())
	assert.Equal(t, []string{
		"Home",
	}, found.Parameters()[0].Hints())
}
