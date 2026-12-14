package recipe_test

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/recipe"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"os"
	"path/filepath"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sourceFile(t *testing.T, dir string, name string, text string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte(text), 0600))
	canonical, err := filepath.EvalSymlinks(path)
	require.NoError(t, err)
	return canonical
}

func declarations(path string) []config.RecipeFiles {
	return []config.RecipeFiles{
		{
			Source: "project/config.toml: recipes[0]",
			Patterns: []string{
				path,
			},
		},
	}
}

func preparedRecipe(t *testing.T, text string, environment map[string]string) (runner.Runner, runner.PreparedInvocation) {
	t.Helper()
	path := sourceFile(t, t.TempDir(), "recipes.ts", text)
	return preparedRecipeFile(t, path, environment)
}

func preparedRecipeFile(t *testing.T, path string, environment map[string]string) (runner.Runner, runner.PreparedInvocation) {
	t.Helper()
	return preparedRecipeWithPlatform(t, path, environment, nil)
}

func preparedRecipeWithPlatform(
	t *testing.T,
	path string,
	environment map[string]string,
	platform runner.PlatformClient,
) (runner.Runner, runner.PreparedInvocation) {
	t.Helper()
	program, err := recipe.Load(context.Background(), declarations(path))
	require.NoError(t, err)
	number, err := domain.NewParameter(domain.ParameterSpec{
		Name:     "number",
		Kind:     domain.LongKind,
		Required: true,
	})
	require.NoError(t, err)
	title, err := domain.NewParameter(domain.ParameterSpec{
		Name: "title",
		Kind: domain.StringKind,
	})
	require.NoError(t, err)
	tags, err := domain.NewParameter(domain.ParameterSpec{
		Name: "tags",
		Kind: domain.StringListKind,
	})
	require.NoError(t, err)
	id, err := domain.NewCapabilityID(domain.ActionKind, "echo")
	require.NoError(t, err)
	echo, err := domain.NewCapability(domain.CapabilitySpec{
		ID: id,
		Parameters: []domain.Parameter{
			number,
			title,
			tags,
		},
		Source: "app",
	})
	require.NoError(t, err)
	id, err = domain.NewCapabilityID(domain.ActionKind, "reject")
	require.NoError(t, err)
	reject, err := domain.NewCapability(domain.CapabilitySpec{
		ID:     id,
		Source: "app",
	})
	require.NoError(t, err)
	token, err := domain.NewParameter(domain.ParameterSpec{
		Name:        "token",
		Kind:        domain.StringKind,
		Environment: "APP_TOKEN",
	})
	require.NoError(t, err)
	id, err = domain.NewCapabilityID(domain.ActionKind, "login")
	require.NoError(t, err)
	login, err := domain.NewCapability(domain.CapabilitySpec{
		ID:         id,
		Parameters: []domain.Parameter{token},
		Source:     "app",
	})
	require.NoError(t, err)
	catalog, err := domain.NewCatalog([]domain.Capability{
		echo,
		reject,
		login,
	})
	require.NoError(t, err)
	app := runner.Runner{
		TargetVariables: func(target domain.Target) map[string]string {
			return map[string]string{"ANDROID_SERIAL": target.Serial}
		},
		Platform: platform,
		Catalog: recipeCatalog{
			catalog: catalog,
		},
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{
				Cwd:     filepath.Dir(path),
				Catalog: program.Catalog(),
				Recipes: program,
			}, nil
		},
	}
	prepared, err := app.Prepare(context.Background(), domain.Invocation{
		Name: "entry",
		Kind: domain.RecipeKind,
	}, environment)
	require.NoError(t, err)
	return app, prepared
}

type recipeCatalog struct {
	catalog domain.Catalog
}

func (c recipeCatalog) Discover(ctx context.Context) ([]domain.Device, error) {
	return []domain.Device{
		{
			Serial: "device",
			State:  domain.DeviceReady,
			Model:  "Test model",
			Packages: []string{
				"app",
			},
		},
	}, nil
}
func (c recipeCatalog) Describe(ctx context.Context, target domain.Target) (runner.Description, error) {
	return runner.Description{Catalog: c.catalog}, nil
}

type recipeAction func(
	ctx context.Context,
	invocation domain.PreparedInvocation,
	onLog func(log domain.Log) error,
) (domain.Outcome, *runner.ExecutionFailure)

func (a recipeAction) Execute(
	ctx context.Context,
	invocation domain.PreparedInvocation,
	onLog func(log domain.Log) error,
) (domain.Outcome, *runner.ExecutionFailure) {
	return a(ctx, invocation, onLog)
}

func preparedHelpers(
	t *testing.T,
	text string,
	environment map[string]string,
	platform runner.PlatformClient,
) (runner.Runner, runner.PreparedInvocation, string) {
	t.Helper()
	cwd := t.TempDir()
	path := sourceFile(t, cwd, "recipes.ts", text)
	app, prepared := preparedRecipeWithPlatform(t, path, environment, platform)
	return app, prepared, filepath.Dir(path)
}

type helperPlatform struct {
	open  func(ctx context.Context, target domain.Target) error
	shell func(ctx context.Context, target domain.Target, text string) (domain.CommandResult, error)
}

func (d helperPlatform) Open(ctx context.Context, target domain.Target) error {
	if d.open != nil {
		return d.open(ctx, target)
	}
	return nil
}
func (d helperPlatform) Shell(ctx context.Context, target domain.Target, text string) (domain.CommandResult, error) {
	return d.shell(ctx, target, text)
}

func assertRecipeData(t *testing.T, expected string, actual json.RawMessage) {
	t.Helper()
	if expected == "" {
		assert.Empty(t, actual)
		return
	}
	decode := func(text []byte) any {
		decoder := json.NewDecoder(bytes.NewReader(text))
		decoder.UseNumber()
		var value any
		require.NoError(t, decoder.Decode(&value))
		return value
	}
	assert.Equal(t, decode([]byte(expected)), decode(actual))
}
