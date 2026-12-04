package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMissingConfigurationUsesDefaultsWithoutCreatingFiles(t *testing.T) {
	where := location(t)
	loaded := settings(t, where)

	selected, err := loaded.Resolve("com.example.app")

	require.NoError(t, err)
	assert.Equal(t, config.Selection{
		GroupNamespaces: true,
		Warnings:        []config.Diagnostic{},
	}, selected)
	_, err = os.Stat(where.XDGConfigHome)
	assert.True(t, os.IsNotExist(err))
}

func TestNearestProjectComposesPersonalThenProjectDeclarations(t *testing.T) {
	where := location(t)
	personal := filepath.Join(where.XDGConfigHome, "quack", "config.toml")
	parent := filepath.Join(where.Dir, ".quack", "config.toml")
	project := filepath.Join(where.Dir, "nested", ".quack", "config.toml")
	writeConfig(t, personal, `[ui]
show-data=true
group-namespaces=false
[[recipes]]
app='com[.]example[.]app|com[.]example[.]other'
files=['personal/*.ts','~/shared.ts']
[[recipes]]
app='example'
files=['ignored.ts']
[[projects]]
app='.*'
path='missing'
`)
	writeConfig(t, parent, `[[recipes]]
app='.*'
files=['ancestor.ts']`)
	writeConfig(t, project, `[[recipes]]
app='com[.]example[.]app'
files=['project.ts']`)
	where.Dir = filepath.Join(where.Dir, "nested", "deep")
	require.NoError(t, os.MkdirAll(where.Dir, 0700))
	loaded := settings(t, where)
	want := config.Selection{
		ProjectRoot: filepath.Dir(filepath.Dir(project)),
		ShowData:    true,
		Warnings:    []config.Diagnostic{},
		Recipes: []config.RecipeFiles{
			{
				Source: personal + ": recipes[0]",
				Root:   filepath.Dir(personal),
				Patterns: []string{
					filepath.Join(filepath.Dir(personal), "personal", "*.ts"),
					filepath.Join(where.Home, "shared.ts"),
				},
			},
			{
				Source: project + ": recipes[0]",
				Root:   filepath.Dir(project),
				Patterns: []string{
					filepath.Join(filepath.Dir(project), "project.ts"),
				},
			},
		},
	}

	selected, err := loaded.Resolve("com.example.app")

	require.NoError(t, err)
	assert.Equal(t, want, selected)
}

func TestExplicitRootOverridesNearestAndMappings(t *testing.T) {
	where := location(t)
	writeConfig(t, filepath.Join(where.Dir, ".quack", "config.toml"), "invalid TOML =")
	writeConfig(t, filepath.Join(where.Dir, "chosen", ".quack", "config.toml"), "")
	root := "chosen"
	where.Project = &root
	loaded := settings(t, where)
	root = "mutated-after-load"

	selected, err := loaded.Resolve("com.example.app")

	require.NoError(t, err)
	assert.Equal(t, filepath.Join(where.Dir, "chosen"), selected.ProjectRoot)
}

func TestPersonalMappingPathsUsePersonalConfigurationDirectory(t *testing.T) {
	where := location(t)
	personal := filepath.Join(where.XDGConfigHome, "quack", "config.toml")
	root := filepath.Join(filepath.Dir(personal), "mapped")
	writeConfig(t, personal, `[[projects]]
app='com[.]example[.]app'
path='mapped'`)
	writeConfig(t, filepath.Join(root, ".quack", "config.toml"), "")
	loaded := settings(t, where)

	selected, err := loaded.Resolve("com.example.app")

	require.NoError(t, err)
	assert.Equal(t, root, selected.ProjectRoot)
}

func TestOverlappingMappingsIdentifyBothDeclarations(t *testing.T) {
	where := location(t)
	personal := filepath.Join(where.XDGConfigHome, "quack", "config.toml")
	writeConfig(t, personal, `[[projects]]
app='com[.]example[.]app'
path='same'
[[projects]]
app='.*'
path='same'`)
	loaded := settings(t, where)

	_, err := loaded.Resolve("com.example.app")

	assert.Equal(t, config.Diagnostic{
		File:    personal,
		Field:   "projects[0], projects[1]",
		Message: `multiple project mappings match app "com.example.app"`,
	}, err)
}

func TestHomeFallbackAndMappedHomeExpansion(t *testing.T) {
	where := location(t)
	where.XDGConfigHome = ""
	writeConfig(t, filepath.Join(where.Home, ".config", "quack", "config.toml"), `[[projects]]
app='.*'
path='~/mapped'`)
	writeConfig(t, filepath.Join(where.Home, "mapped", ".quack", "config.toml"), "")
	loaded := settings(t, where)

	selected, err := loaded.Resolve("com.example.app")

	require.NoError(t, err)
	assert.Equal(t, filepath.Join(where.Home, "mapped"), selected.ProjectRoot)
}

func TestUnknownKeysWarnWithSourceAndKnownFieldsStillApply(t *testing.T) {
	where := location(t)
	file := filepath.Join(where.XDGConfigHome, "quack", "config.toml")
	writeConfig(t, file, "mystery = true\n[ui]\nshow-data = true\n")
	loaded := settings(t, where)

	selected, err := loaded.Resolve("com.example.app")

	require.NoError(t, err)
	assert.True(t, selected.ShowData)
	assert.Equal(t, []config.Diagnostic{
		{
			File:    file,
			Field:   "mystery",
			Line:    1,
			Column:  1,
			Message: "unknown key",
		},
	}, selected.Warnings)
}

func TestInvalidConfigurationIdentifiesFileAndField(t *testing.T) {
	cases := []struct {
		name    string
		text    string
		field   string
		message string
	}{
		{
			"bad app pattern",
			"[[recipes]]\napp='['\nfiles=[]",
			"recipes[0].app",
			"invalid whole-package regex",
		},
		{
			"missing app scope",
			"[[recipes]]\nfiles=[]",
			"recipes[0].app",
			"invalid whole-package regex",
		},
		{
			"missing files",
			"[[recipes]]\napp='.*'",
			"recipes[0].files",
			"must be a string array",
		},
		{
			"empty path",
			"[[recipes]]\napp='.*'\nfiles=['']",
			"recipes[0].files",
			"file pattern must be nonempty",
		},
		{
			"bad glob after wildcard",
			"[[recipes]]\napp='.*'\nfiles=['recipes/*.ts/[']",
			"recipes[0].files",
			"invalid file glob",
		},
		{
			"bad glob",
			"[[recipes]]\napp='.*'\nfiles=['[']",
			"recipes[0].files",
			"invalid file glob",
		},
		{
			"bad mapping pattern",
			"[[projects]]\napp='['\npath='root'",
			"projects[0].app",
			"invalid whole-package regex",
		},
		{
			"missing mapping path",
			"[[projects]]\napp='.*'",
			"projects[0].path",
			"must be nonempty",
		},
		{
			"unsupported home",
			"[[projects]]\napp='.*'\npath='~other'",
			"projects[0].path",
			"unsupported home expansion; use ~ or ~/",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			where := location(t)
			file := filepath.Join(where.XDGConfigHome, "quack", "config.toml")
			writeConfig(t, file, tc.text)

			_, err := config.Load(where)

			assert.Equal(t, config.Diagnostic{
				File:    file,
				Field:   tc.field,
				Message: tc.message,
			}, err)
		})
	}
}

func TestMalformedTOMLAndWrongTypesIdentifySourcePosition(t *testing.T) {
	cases := []string{
		"[broken",
		"recipes = 42",
		"[ui]\nshow-data = 'yes'",
	}
	for _, text := range cases {
		t.Run(text, func(t *testing.T) {
			where := location(t)
			file := filepath.Join(where.XDGConfigHome, "quack", "config.toml")
			writeConfig(t, file, text)

			_, err := config.Load(where)

			var problem config.Diagnostic
			require.ErrorAs(t, err, &problem)
			assert.Equal(t, file, problem.File)
			assert.Positive(t, problem.Line)
			assert.Positive(t, problem.Column)
			assert.Equal(t, "invalid TOML or field type", problem.Message)
		})
	}
}

func TestProjectRejectsPersonalSections(t *testing.T) {
	cases := []struct {
		section string
		text    string
	}{
		{
			"ui",
			"[ui]\n",
		},
		{
			"projects",
			"projects=[]\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.section, func(t *testing.T) {
			where := location(t)
			file := filepath.Join(where.Dir, ".quack", "config.toml")
			writeConfig(t, file, tc.text)
			loaded := settings(t, where)

			_, err := loaded.Resolve("com.example.app")

			var problem config.Diagnostic
			require.ErrorAs(t, err, &problem)
			assert.Equal(t, config.Diagnostic{
				File:    file,
				Field:   tc.section,
				Message: "section is personal-only",
			}, problem)
		})
	}
}

func TestSelectedProjectRequiresConfiguration(t *testing.T) {
	where := location(t)
	root := "."
	where.Project = &root
	loaded := settings(t, where)

	_, err := loaded.Resolve("com.example.app")

	var problem config.Diagnostic
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, filepath.Join(where.Dir, ".quack", "config.toml"), problem.File)
	assert.Contains(t, err.Error(), "--project")
}

func TestExplicitMetadataDirectoryIsRejectedThroughSymlink(t *testing.T) {
	where := location(t)
	metadata := filepath.Join(where.Dir, ".quack")
	require.NoError(t, os.Mkdir(metadata, 0700))
	root := filepath.Join(where.Dir, "alias")
	require.NoError(t, os.Symlink(metadata, root))
	where.Project = &root
	loaded := settings(t, where)

	_, err := loaded.Resolve("com.example.app")

	assert.Equal(t, config.Diagnostic{
		File:    "--project",
		Message: "select the project root containing .quack/config.toml",
	}, err)
}

func TestSelectionMutationDoesNotChangeSettings(t *testing.T) {
	where := location(t)
	writeConfig(t, filepath.Join(where.XDGConfigHome, "quack", "config.toml"), "[[recipes]]\napp='.*'\nfiles=['a.ts']")
	loaded := settings(t, where)
	before, err := loaded.Resolve("com.example.app")
	require.NoError(t, err)

	changed, err := loaded.Resolve("com.example.app")
	require.NoError(t, err)
	changed.Recipes[0].Patterns[0] = "mutated"
	after, err := loaded.Resolve("com.example.app")

	require.NoError(t, err)
	assert.Equal(t, before, after)
}

func TestExplicitEmptyRootDoesNotFallBack(t *testing.T) {
	where := location(t)
	root := ""
	where.Project = &root
	loaded := settings(t, where)

	_, err := loaded.Resolve("com.example.app")

	assert.Equal(t, config.Diagnostic{
		File:    "--project",
		Message: "project root must be nonempty",
	}, err)
}

func TestZeroSettingsCannotResolve(t *testing.T) {
	var loaded config.Settings

	_, err := loaded.Resolve("com.example.app")

	assert.EqualError(t, err, "configuration has not been loaded")
}

func TestNearestProjectMarkerRequiresConfiguration(t *testing.T) {
	where := location(t)
	require.NoError(t, os.Mkdir(filepath.Join(where.Dir, ".quack"), 0700))
	loaded := settings(t, where)

	_, err := loaded.Resolve("com.example.app")

	var problem config.Diagnostic
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, filepath.Join(where.Dir, ".quack", "config.toml"), problem.File)
}

func TestNonmatchingWholePackageMappingDoesNotSelectProject(t *testing.T) {
	where := location(t)
	writeConfig(t, filepath.Join(where.XDGConfigHome, "quack", "config.toml"), "[[projects]]\napp='example'\npath='missing'")
	loaded := settings(t, where)

	selected, err := loaded.Resolve("com.example.app")

	require.NoError(t, err)
	assert.Empty(t, selected.ProjectRoot)
}

func TestRelativeXDGHomeIsRejected(t *testing.T) {
	where := location(t)
	where.XDGConfigHome = "relative"

	_, err := config.Load(where)

	assert.Equal(t, config.Diagnostic{
		File:    "XDG_CONFIG_HOME",
		Message: "must be an absolute path",
	}, err)
}

func TestDiagnosticRendersFilePositionAndField(t *testing.T) {
	problem := config.Diagnostic{
		File:    "config.toml",
		Field:   "ui.unknown",
		Line:    3,
		Column:  2,
		Message: "unknown key",
	}

	text := problem.Error()

	assert.Equal(t, "config.toml:3:2: ui.unknown: unknown key", text)
}

func TestExplicitSymlinkedMetadataDirectoryIsRejected(t *testing.T) {
	where := location(t)
	shared := filepath.Join(where.Dir, "shared-config")
	require.NoError(t, os.Mkdir(shared, 0700))
	root := filepath.Join(where.Dir, ".quack")
	require.NoError(t, os.Symlink(shared, root))
	where.Project = &root
	loaded := settings(t, where)

	_, err := loaded.Resolve("com.example.app")

	assert.Equal(t, config.Diagnostic{
		File:    "--project",
		Message: "select the project root containing .quack/config.toml",
	}, err)
}
