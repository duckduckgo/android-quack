package bootstrap_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/bootstrap"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var target = domain.Target{Serial: "emulator-5554", Package: "com.example.app"}

func TestLocationCapturesDirectoryAndConfigPaths(t *testing.T) {
	dir, home, xdg := isolate(t)

	location, err := bootstrap.Location("")

	require.NoError(t, err)
	assert.Equal(t, dir, location.Dir)
	assert.Equal(t, home, location.Home)
	assert.Equal(t, xdg, location.XDGConfigHome)
	assert.Nil(t, location.Project)
}

func TestLocationKeepsExplicitProject(t *testing.T) {
	isolate(t)

	location, err := bootstrap.Location("../app")

	require.NoError(t, err)
	require.NotNil(t, location.Project)
	assert.Equal(t, "../app", *location.Project)
}

func TestEnvironmentReturnsIndependentSnapshot(t *testing.T) {
	t.Setenv("QUACK_BOOTSTRAP_TEST", "key=value")

	environment := bootstrap.Environment()
	environment["QUACK_BOOTSTRAP_TEST"] = "changed"

	assert.Equal(t, "key=value", bootstrap.Environment()["QUACK_BOOTSTRAP_TEST"])
	assert.Equal(t, "key=value", os.Getenv("QUACK_BOOTSTRAP_TEST"))
}

func TestNewUsesSuppliedEnvironmentForDeviceFallback(t *testing.T) {
	app := bootstrap.New("", map[string]string{"ANDROID_SERIAL": "emulator-5554"}, nil)

	assert.Equal(t, domain.DeviceFilter{Serial: "emulator-5554", Source: "ANDROID_SERIAL"}, app.DeviceFallback)
	assert.Equal(t, map[string]string{"ANDROID_SERIAL": "other"}, app.TargetVariables(domain.Target{Serial: "other"}))
}

func TestLocalCatalogWithoutConfigurationUsesWorkingDirectory(t *testing.T) {
	dir, _, _ := isolate(t)
	app := bootstrap.New("", nil, nil)

	local, err := app.LocalCatalog(context.Background(), target)

	require.NoError(t, err)
	assert.Equal(t, dir, local.Cwd)
	assert.Empty(t, local.Catalog.All())
}

func TestLocalCatalogReportsConfigurationWarnings(t *testing.T) {
	_, _, xdg := isolate(t)
	writeConfig(t, xdg, "unknown_setting = true\n")
	var warnings []error
	app := bootstrap.New("", nil, func(warning error) error {
		warnings = append(warnings, warning)
		return nil
	})

	_, err := app.LocalCatalog(context.Background(), target)

	require.NoError(t, err)
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Error(), "unknown_setting")
}

func TestLocalCatalogStopsWhenWarningCallbackFails(t *testing.T) {
	_, _, xdg := isolate(t)
	writeConfig(t, xdg, "unknown_setting = true\n")
	sinkError := errors.New("output closed")
	app := bootstrap.New("", nil, func(error) error {
		return sinkError
	})

	_, err := app.LocalCatalog(context.Background(), target)

	assert.ErrorIs(t, err, sinkError)
}

func TestLocalCatalogRejectsMissingExplicitProject(t *testing.T) {
	isolate(t)
	app := bootstrap.New("missing", nil, nil)

	_, err := app.LocalCatalog(context.Background(), target)

	assert.Error(t, err)
}

// isolate runs the test in an empty directory with private home and XDG paths.
func isolate(t *testing.T) (dir string, home string, xdg string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	dir = filepath.Join(root, "work")
	home = filepath.Join(root, "home")
	xdg = filepath.Join(root, "xdg")
	for _, path := range []string{dir, home, xdg} {
		require.NoError(t, os.MkdirAll(path, 0o700))
	}
	t.Chdir(dir)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	return dir, home, xdg
}

func writeConfig(t *testing.T, xdg string, content string) {
	t.Helper()
	path := filepath.Join(xdg, "quack", "config.toml")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}
