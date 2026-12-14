package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const starter = "const greeting = 'hello';\n"
const editorTypes = "declare module 'quack' {}\n"
const reference = "\n[[recipes]]\napp = '.*'\nfiles = ['recipes.ts']\n"

func TestInitializeProjectCreatesRecipeFiles(t *testing.T) {
	where := location(t)
	path := filepath.Join(where.Dir, ".quack", "config.toml")

	result, err := config.Initialize(where, false, starter, editorTypes)

	require.NoError(t, err)
	assert.Equal(t, path, result.Path)
	assert.True(t, result.Created)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "# Project configuration.\n"+reference, string(data))
	entries, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	require.Len(t, entries, 3)
	assert.Equal(t, "config.toml", entries[0].Name())
	assert.Equal(t, "quack.d.ts", entries[1].Name())
	assert.Equal(t, "recipes.ts", entries[2].Name())
	selected, err := settings(t, where).Resolve("com.example.app")
	require.NoError(t, err)
	assert.Equal(t, where.Dir, selected.ProjectRoot)
}

func TestInitializePersonalCreatesDefaultPreferences(t *testing.T) {
	where := location(t)
	path := filepath.Join(where.XDGConfigHome, "quack", "config.toml")

	result, err := config.Initialize(where, true, starter, editorTypes)

	require.NoError(t, err)
	assert.Equal(t, path, result.Path)
	assert.True(t, result.Created)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "[ui]\nshow-data = false\ngroup-namespaces = true\n"+reference, string(data))
	selected, err := settings(t, where).Resolve("com.example.app")
	require.NoError(t, err)
	assert.Equal(t, config.Selection{
		GroupNamespaces: true,
		Warnings:        []config.Diagnostic{},
		Recipes: []config.RecipeFiles{
			{
				Source: path + ": recipes[0]",
				Root:   filepath.Dir(path),
				Patterns: []string{
					filepath.Join(filepath.Dir(path), "recipes.ts"),
				},
			},
		},
	}, selected)
	_, err = os.Stat(filepath.Join(where.Dir, ".quack"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestInitializePersonalUsesHomeFallback(t *testing.T) {
	where := location(t)
	where.XDGConfigHome = ""
	path := filepath.Join(where.Home, ".config", "quack", "config.toml")

	result, err := config.Initialize(where, true, starter, editorTypes)

	require.NoError(t, err)
	assert.Equal(t, path, result.Path)
	assert.True(t, result.Created)
	assert.FileExists(t, path)
}

func TestInitializeProjectPreservesInvalidExistingBytes(t *testing.T) {
	where := location(t)
	path := filepath.Join(where.Dir, ".quack", "config.toml")
	text := "# Keep this comment\r\ninvalid TOML =\x00\xff"
	writeConfig(t, path, text)

	result, err := config.Initialize(where, false, starter, editorTypes)

	var problem config.Diagnostic
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, path, problem.File)
	assert.Nil(t, result.Files)
	assert.NoFileExists(t, filepath.Join(filepath.Dir(path), "recipes.ts"))
	assert.NoFileExists(t, filepath.Join(filepath.Dir(path), "quack.d.ts"))
	assert.Equal(t, path, result.Path)
	assert.False(t, result.Created)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, []byte(text), data)
}

func TestInitializePersonalPreservesExistingPreferences(t *testing.T) {
	where := location(t)
	path := filepath.Join(where.XDGConfigHome, "quack", "config.toml")
	text := "# My preferences\n[ui]\nshow-data=true\ngroup-namespaces=false\n"
	writeConfig(t, path, text)

	result, err := config.Initialize(where, true, starter, editorTypes)

	require.NoError(t, err)
	assert.Equal(t, path, result.Path)
	assert.False(t, result.Created)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, text+reference, string(data))
}

func TestInitializeProjectUsesRequestedRootWithoutAncestorLookup(t *testing.T) {
	where := location(t)
	writeConfig(t, filepath.Join(where.Dir, ".quack", "config.toml"), "ancestor")
	where.Dir = filepath.Join(where.Dir, "nested")
	require.NoError(t, os.Mkdir(where.Dir, 0700))
	root := "../chosen"
	where.Project = &root
	path := filepath.Join(filepath.Dir(where.Dir), "chosen", ".quack", "config.toml")
	require.NoError(t, os.Mkdir(filepath.Dir(filepath.Dir(path)), 0700))

	result, err := config.Initialize(where, false, starter, editorTypes)

	require.NoError(t, err)
	assert.Equal(t, path, result.Path)
	assert.True(t, result.Created)
	assert.FileExists(t, path)
	_, err = os.Stat(filepath.Join(where.Dir, ".quack"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestInitializeProjectUsesCurrentDirectoryWithinExistingProject(t *testing.T) {
	where := location(t)
	writeConfig(t, filepath.Join(where.Dir, ".quack", "config.toml"), "ancestor")
	where.Dir = filepath.Join(where.Dir, "nested")
	require.NoError(t, os.Mkdir(where.Dir, 0700))
	path := filepath.Join(where.Dir, ".quack", "config.toml")

	result, err := config.Initialize(where, false, starter, editorTypes)

	require.NoError(t, err)
	assert.Equal(t, path, result.Path)
	assert.True(t, result.Created)
	assert.FileExists(t, path)
}

func TestInitializeRejectsInvalidLocationBeforeCreatingConfiguration(t *testing.T) {
	cases := []struct {
		name string
		dir  string
		home string
		xdg  string
	}{
		{
			name: "zero",
		},
		{
			name: "relative working directory",
			dir:  "relative",
			home: "/home",
		},
		{
			name: "relative home",
			dir:  "/project",
			home: "relative",
		},
		{
			name: "relative XDG",
			dir:  "/project",
			home: "/home",
			xdg:  "relative",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			where := config.Location{
				Dir:           tc.dir,
				Home:          tc.home,
				XDGConfigHome: tc.xdg,
			}

			result, err := config.Initialize(where, false, starter, editorTypes)

			require.Error(t, err)
			assert.Equal(t, config.Initialization{}, result)
		})
	}
}

func TestInitializeRejectsQuackDirectoryAndItsAlias(t *testing.T) {
	where := location(t)
	quack := filepath.Join(where.Dir, ".quack")
	alias := filepath.Join(where.Dir, "alias")
	require.NoError(t, os.Mkdir(quack, 0700))
	require.NoError(t, os.Symlink(quack, alias))
	cases := []string{
		quack,
		alias,
	}
	for _, root := range cases {
		t.Run(filepath.Base(root), func(t *testing.T) {
			where.Project = &root

			result, err := config.Initialize(where, false, starter, editorTypes)

			assert.Equal(t, config.Diagnostic{
				File:    root,
				Message: "select the project root containing .quack/config.toml",
			}, err)
			assert.Equal(t, config.Initialization{}, result)
			_, err = os.Stat(filepath.Join(quack, ".quack"))
			assert.ErrorIs(t, err, os.ErrNotExist)
		})
	}
}

func TestInitializeRejectsEmptyExplicitProject(t *testing.T) {
	where := location(t)
	root := ""
	where.Project = &root

	result, err := config.Initialize(where, false, starter, editorTypes)

	assert.Equal(t, config.Diagnostic{
		File:    "--project",
		Message: "project root must be nonempty",
	}, err)
	assert.Equal(t, config.Initialization{}, result)
}

func TestInitializeProjectExpandsHomeRoot(t *testing.T) {
	where := location(t)
	root := "~/chosen"
	where.Project = &root
	path := filepath.Join(where.Home, "chosen", ".quack", "config.toml")
	require.NoError(t, os.Mkdir(filepath.Dir(filepath.Dir(path)), 0700))

	result, err := config.Initialize(where, false, starter, editorTypes)

	require.NoError(t, err)
	assert.Equal(t, path, result.Path)
	assert.True(t, result.Created)
	assert.FileExists(t, path)
}

func TestInitializeRejectsMissingProjectWithoutCreatingRoot(t *testing.T) {
	where := location(t)
	root := filepath.Join(where.Dir, "missing")
	where.Project = &root

	result, err := config.Initialize(where, false, starter, editorTypes)

	var problem config.Diagnostic
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, root, problem.File)
	assert.Equal(t, config.Initialization{}, result)
	_, err = os.Stat(root)
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestInitializeRejectsBrokenConfigurationSymlink(t *testing.T) {
	where := location(t)
	path := filepath.Join(where.Dir, ".quack", "config.toml")
	target := filepath.Join(where.Dir, "missing.toml")
	require.NoError(t, os.Mkdir(filepath.Dir(path), 0700))
	require.NoError(t, os.Symlink(target, path))

	result, err := config.Initialize(where, false, starter, editorTypes)

	require.ErrorIs(t, err, os.ErrNotExist)
	assert.Equal(t, path, result.Path)
	assert.False(t, result.Created)
	link, err := os.Readlink(path)
	require.NoError(t, err)
	assert.Equal(t, target, link)
	_, err = os.Stat(target)
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestInitializePersonalRejectsProjectSelection(t *testing.T) {
	where := location(t)
	root := "chosen"
	where.Project = &root

	result, err := config.Initialize(where, true, starter, editorTypes)

	assert.Equal(t, config.Diagnostic{
		File:    "--project",
		Message: "cannot select a project for personal initialization",
	}, err)
	assert.Equal(t, config.Initialization{}, result)
	_, err = os.Stat(where.XDGConfigHome)
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestInitializePreservesSymlinkToExistingConfiguration(t *testing.T) {
	where := location(t)
	path := filepath.Join(where.Dir, ".quack", "config.toml")
	target := filepath.Join(where.Dir, "shared.toml")
	writeConfig(t, target, "# My existing bytes\n")
	require.NoError(t, os.Mkdir(filepath.Dir(path), 0700))
	require.NoError(t, os.Symlink(target, path))

	result, err := config.Initialize(where, false, starter, editorTypes)

	require.NoError(t, err)
	assert.Equal(t, path, result.Path)
	assert.False(t, result.Created)
	link, err := os.Readlink(path)
	require.NoError(t, err)
	assert.Equal(t, target, link)
	data, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "# My existing bytes\n"+reference, string(data))
}

func TestInitializeRejectsDirectoryAtConfigurationPath(t *testing.T) {
	where := location(t)
	path := filepath.Join(where.Dir, ".quack", "config.toml")
	require.NoError(t, os.MkdirAll(path, 0700))

	result, err := config.Initialize(where, false, starter, editorTypes)

	assert.Equal(t, config.Diagnostic{
		File:    path,
		Message: "configuration must be a regular file",
	}, err)
	assert.Equal(t, path, result.Path)
	assert.False(t, result.Created)
	assert.DirExists(t, path)
}

func TestConcurrentInitializationPublishesOneCompleteConfiguration(t *testing.T) {
	where := location(t)
	path := filepath.Join(where.Dir, ".quack", "config.toml")
	type response struct {
		result config.Initialization
		err    error
	}
	responses := make(chan response, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			result, err := config.Initialize(where, false, starter, editorTypes)
			responses <- response{
				result: result,
				err:    err,
			}
		}()
	}

	close(start)
	first, second := <-responses, <-responses

	require.NoError(t, first.err)
	require.NoError(t, second.err)
	assert.Equal(t, path, first.result.Path)
	assert.Equal(t, path, second.result.Path)
	assert.NotEqual(t, first.result.Created, second.result.Created)
	for i := range 3 {
		assert.NotEqual(t, first.result.Files[i].Created, second.result.Files[i].Created)
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "# Project configuration.\n"+reference, string(data))
	entries, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	require.Len(t, entries, 3)
	assert.Equal(t, "config.toml", entries[0].Name())
	assert.Equal(t, "quack.d.ts", entries[1].Name())
	assert.Equal(t, "recipes.ts", entries[2].Name())
}

func TestInitializeReportsEveryCreatedFile(t *testing.T) {
	where := location(t)
	base := filepath.Join(where.Dir, ".quack")

	result, err := config.Initialize(where, false, starter, editorTypes)

	require.NoError(t, err)
	assert.Equal(t, []config.InitializationFile{
		{
			Path:    filepath.Join(base, "config.toml"),
			Created: true,
		},
		{
			Path:    filepath.Join(base, "recipes.ts"),
			Created: true,
		},
		{
			Path:    filepath.Join(base, "quack.d.ts"),
			Created: true,
		},
	}, result.Files)
	data, err := os.ReadFile(filepath.Join(base, "recipes.ts"))
	require.NoError(t, err)
	assert.Equal(t, starter, string(data))
	data, err = os.ReadFile(filepath.Join(base, "quack.d.ts"))
	require.NoError(t, err)
	assert.Equal(t, editorTypes, string(data))
}

func TestRepeatedInitializationPreservesCustomizedFilesAndReplacesEditorTypes(t *testing.T) {
	where := location(t)
	base := filepath.Join(where.Dir, ".quack")
	text := "# Keep formatting\r\n[[recipes]]\r\napp=\".*\"\r\nfiles=[\"other.ts\",\"recipes.ts\"]"
	writeConfig(t, filepath.Join(base, "config.toml"), text)
	writeConfig(t, filepath.Join(base, "recipes.ts"), "// custom starter\n")
	writeConfig(t, filepath.Join(base, "quack.d.ts"), "// custom types\n")

	first, err := config.Initialize(where, false, starter, editorTypes)
	require.NoError(t, err)
	second, err := config.Initialize(where, false, starter, editorTypes)

	require.NoError(t, err)
	expected := config.Initialization{
		Path: filepath.Join(base, "config.toml"),
		Files: []config.InitializationFile{
			{
				Path: filepath.Join(base, "config.toml"),
			},
			{
				Path: filepath.Join(base, "recipes.ts"),
			},
			{
				Path:    filepath.Join(base, "quack.d.ts"),
				Updated: true,
			},
		},
	}
	assert.Equal(t, expected, first)
	expected.Files[2].Updated = false
	assert.Equal(t, expected, second)
	for _, file := range []struct {
		name string
		text string
	}{
		{
			"config.toml",
			text,
		},
		{
			"recipes.ts",
			"// custom starter\n",
		},
		{
			"quack.d.ts",
			editorTypes,
		},
	} {
		data, err := os.ReadFile(filepath.Join(base, file.name))
		require.NoError(t, err)
		assert.Equal(t, file.text, string(data))
	}
}

func TestInitializeReplacesEditorTypesThroughSymlink(t *testing.T) {
	where := location(t)
	base := filepath.Join(where.Dir, ".quack")
	target := filepath.Join(where.Home, "shared.d.ts")
	writeConfig(t, target, "// old types\n")
	require.NoError(t, os.Chmod(target, 0644))
	require.NoError(t, os.MkdirAll(base, 0700))
	path := filepath.Join(base, "quack.d.ts")
	require.NoError(t, os.Symlink(target, path))

	result, err := config.Initialize(where, false, starter, editorTypes)

	require.NoError(t, err)
	assert.Equal(t, config.InitializationFile{
		Path:    path,
		Updated: true,
	}, result.Files[2])
	info, err := os.Lstat(path)
	require.NoError(t, err)
	assert.Equal(t, os.ModeSymlink, info.Mode().Type())
	data, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, editorTypes, string(data))
	info, err = os.Stat(target)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0644), info.Mode().Perm())
}

func TestInitializePreservesScopedReference(t *testing.T) {
	where := location(t)
	path := filepath.Join(where.Dir, ".quack", "config.toml")
	text := "# Keep comment without final newline\n[[recipes]]\napp='com.example'\nfiles=['recipes.ts'] # scoped"
	writeConfig(t, path, text)

	result, err := config.Initialize(where, false, starter, editorTypes)

	require.NoError(t, err)
	assert.Equal(t, config.InitializationFile{
		Path: path,
	}, result.Files[0])
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, text, string(data))
	selected, err := settings(t, where).Resolve("another.app")
	require.NoError(t, err)
	assert.Empty(t, selected.Recipes)
}

func TestInitializeSkipsStarterForCustomRecipeEntries(t *testing.T) {
	where := location(t)
	base := filepath.Join(where.Dir, ".quack")
	path := filepath.Join(base, "config.toml")
	text := "[[recipes]]\napp='com.example'\nfiles=['recipes/*.ts']\n"
	writeConfig(t, path, text)

	result, err := config.Initialize(where, false, starter, editorTypes)

	require.NoError(t, err)
	assert.Equal(t, config.Initialization{
		Path: path,
		Files: []config.InitializationFile{
			{
				Path: path,
			},
			{
				Path:    filepath.Join(base, "quack.d.ts"),
				Created: true,
			},
		},
	}, result)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, text, string(data))
	_, err = os.Stat(filepath.Join(base, "recipes.ts"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestConcurrentInitializationAppendsOnlyOneReference(t *testing.T) {
	where := location(t)
	path := filepath.Join(where.Dir, ".quack", "config.toml")
	text := "# Existing config\n"
	writeConfig(t, path, text)
	results := make(chan error, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			_, err := config.Initialize(where, false, starter, editorTypes)
			results <- err
		}()
	}

	close(start)
	first, second := <-results, <-results

	require.NoError(t, first)
	require.NoError(t, second)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, text+reference, string(data))
}

func TestInitializeRejectsInvalidRecipeScopeBeforePublishingAssets(t *testing.T) {
	where := location(t)
	path := filepath.Join(where.Dir, ".quack", "config.toml")
	text := "[[recipes]]\napp='['\nfiles=['recipes.ts']\n"
	writeConfig(t, path, text)

	result, err := config.Initialize(where, false, starter, editorTypes)

	assert.Equal(t, config.Diagnostic{
		File:    path,
		Field:   "recipes[0].app",
		Message: "invalid whole-package regex",
	}, err)
	assert.Equal(t, config.Initialization{
		Path: path,
	}, result)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, text, string(data))
	assert.NoFileExists(t, filepath.Join(filepath.Dir(path), "recipes.ts"))
	assert.NoFileExists(t, filepath.Join(filepath.Dir(path), "quack.d.ts"))
}

func TestInitializeReportsCompletedFilesWhenEditorPublicationFails(t *testing.T) {
	where := location(t)
	base := filepath.Join(where.Dir, ".quack")
	require.NoError(t, os.MkdirAll(filepath.Join(base, "quack.d.ts"), 0700))

	result, err := config.Initialize(where, false, starter, editorTypes)

	require.Error(t, err)
	assert.Equal(t, []config.InitializationFile{
		{
			Path:    filepath.Join(base, "config.toml"),
			Created: true,
		},
		{
			Path:    filepath.Join(base, "recipes.ts"),
			Created: true,
		},
	}, result.Files)
	data, err := os.ReadFile(filepath.Join(base, "recipes.ts"))
	require.NoError(t, err)
	assert.Equal(t, starter, string(data))
	assert.DirExists(t, filepath.Join(base, "quack.d.ts"))
}

func TestConcurrentInitializationCoordinatesSharedConfigurationSymlinks(t *testing.T) {
	first := location(t)
	second := location(t)
	target := filepath.Join(first.Home, "shared.toml")
	text := "# Shared configuration\n"
	writeConfig(t, target, text)
	for _, where := range []config.Location{
		first,
		second,
	} {
		path := filepath.Join(where.Dir, ".quack", "config.toml")
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
		require.NoError(t, os.Symlink(target, path))
	}
	results := make(chan error, 2)
	start := make(chan struct{})
	for _, where := range []config.Location{
		first,
		second,
	} {
		go func() {
			<-start
			_, err := config.Initialize(where, false, starter, editorTypes)
			results <- err
		}()
	}

	close(start)
	firstErr, secondErr := <-results, <-results

	require.NoError(t, firstErr)
	require.NoError(t, secondErr)
	data, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, text+reference, string(data))
	for _, where := range []config.Location{
		first,
		second,
	} {
		link, err := os.Readlink(filepath.Join(where.Dir, ".quack", "config.toml"))
		require.NoError(t, err)
		assert.Equal(t, target, link)
	}
}
