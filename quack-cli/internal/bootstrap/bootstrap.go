// Package bootstrap composes the Android and recipe adapters for the Quack CLI and TUI.
package bootstrap

import (
	"context"
	"os"
	"strings"

	"github.com/duckduckgo/android-quack/quack-cli/internal/android"
	"github.com/duckduckgo/android-quack/quack-cli/internal/config"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/recipe"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
)

// New wires a runner with Android transport and configured local recipes.
// Configuration and recipe loading occur after target selection. A nil onWarning
// discards configuration warnings; a callback error stops catalog loading.
// Warning callbacks run inline. Each catalog load captures the current directory
// and configuration paths through Location. The supplied environment sets the
// device-selection fallback; callers pass argument environment to runner.Prepare.
func New(project string, environment map[string]string, onWarning func(warning error) error) runner.Runner {
	client := android.Client{}
	app := runner.Runner{
		Catalog:         client,
		Executor:        client,
		Platform:        client,
		DeviceFallback:  android.DeviceFallback(environment),
		TargetVariables: android.TargetVariables,
	}
	app.LocalCatalog = func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
		location, err := Location(project)
		if err != nil {
			return runner.LocalCapabilities{}, err
		}
		settings, err := config.Load(location)
		if err != nil {
			return runner.LocalCapabilities{}, err
		}
		selected, err := settings.Resolve(target.Package)
		for _, warning := range selected.Warnings {
			if onWarning != nil {
				if writeErr := onWarning(warning); writeErr != nil {
					return runner.LocalCapabilities{}, writeErr
				}
			}
		}
		if err != nil {
			return runner.LocalCapabilities{}, err
		}
		program, err := recipe.Load(ctx, selected.Recipes)
		if err != nil {
			return runner.LocalCapabilities{}, err
		}
		cwd := location.Dir
		if selected.ProjectRoot != "" {
			cwd = selected.ProjectRoot
		}
		return runner.LocalCapabilities{
			Cwd:     cwd,
			Catalog: program.Catalog(),
			Recipes: program,
		}, nil
	}
	return app
}

// Location captures the current directory and personal configuration paths.
// A nonempty project supplies an explicit project root to configuration lookup.
func Location(project string) (config.Location, error) {
	dir, err := os.Getwd()
	if err != nil {
		return config.Location{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return config.Location{}, err
	}
	location := config.Location{
		Dir:           dir,
		Home:          home,
		XDGConfigHome: os.Getenv("XDG_CONFIG_HOME"),
	}
	if project != "" {
		location.Project = &project
	}
	return location, nil
}

// Environment returns an independent snapshot of the process environment.
func Environment() map[string]string {
	values := map[string]string{}
	for _, entry := range os.Environ() {
		name, value, _ := strings.Cut(entry, "=")
		values[name] = value
	}
	return values
}
