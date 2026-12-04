package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/config"
	"github.com/stretchr/testify/require"
)

func location(t *testing.T) config.Location {
	t.Helper()
	root := t.TempDir()
	return config.Location{
		Dir:           root,
		Home:          root,
		XDGConfigHome: filepath.Join(root, "personal"),
	}
}

func writeConfig(t *testing.T, path string, text string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte(text), 0600))
}

func settings(t *testing.T, location config.Location) config.Settings {
	t.Helper()
	loaded, err := config.Load(location)
	require.NoError(t, err)
	return loaded
}
