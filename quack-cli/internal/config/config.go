// Package config owns TOML configuration, project lookup, app scopes, and path
// bases. It parses recipe file declarations without loading or executing them.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Location supplies environmental facts. Dir and Home must be absolute.
// XDGConfigHome may be empty for the Home/.config fallback. Project selects an
// exact root relative to Dir or absolute; a nonnil empty value fails in Resolve.
// A nonempty XDGConfigHome must be absolute. Load copies Project when nonnil.
type Location struct {
	Dir           string
	Home          string
	XDGConfigHome string
	Project       *string
}

// Diagnostic identifies a configuration problem without including file contents.
// Line and Column are one-based when available for decoding failures and unknown
// keys. Semantic failures identify Field instead. Entry indexes in Field and
// source labels are zero-based.
type Diagnostic struct {
	File    string
	Field   string
	Line    int
	Column  int
	Message string
}

// Error describes the source and problem.
func (d Diagnostic) Error() string {
	source := d.File
	if d.Line > 0 {
		source += fmt.Sprintf(":%d:%d", d.Line, d.Column)
	}
	if d.Field != "" {
		source += ": " + d.Field
	}
	return source + ": " + d.Message
}

type recipe struct {
	App   string   `toml:"app"`
	Files []string `toml:"files"`
}
type project struct {
	App  string `toml:"app"`
	Path string `toml:"path"`
}
type document struct {
	UI struct {
		ShowData        *bool `toml:"show-data"`
		GroupNamespaces *bool `toml:"group-namespaces"`
	} `toml:"ui"`
	Recipes  []recipe  `toml:"recipes"`
	Projects []project `toml:"projects"`
}
type source struct {
	path     string
	doc      document
	warnings []Diagnostic
}

// Settings retains personal configuration and project lookup inputs. Construct
// it with Load. Its zero value is invalid. Resolve reads project files afresh.
type Settings struct {
	location Location
	personal source
	valid    bool
}

// RecipeFiles contains absolute patterns for an app. Source identifies the
// declaring file and entry. Root is the declaring configuration directory used
// for local imports. Globs remain unexpanded until recipe discovery.
type RecipeFiles struct {
	Source   string
	Root     string
	Patterns []string
}

// Selection contains personal declarations followed by project declarations.
// ProjectRoot is empty without a project. UI settings are personal. ShowData
// defaults to false and GroupNamespaces defaults to true. Collections
// belong to the caller; changing them cannot alter later resolutions.
type Selection struct {
	ProjectRoot     string
	Recipes         []RecipeFiles
	Warnings        []Diagnostic
	ShowData        bool
	GroupNamespaces bool
}

// Load reads and validates personal configuration. Missing configuration uses
// defaults and creates no files. Unknown keys are warnings returned by Resolve.
// Known sections are validated even when their app scopes do not match. Project
// lookup and validation of an explicit project root occur later in Resolve.
// A failure returns zero Settings.
func Load(location Location) (Settings, error) {
	base, err := configBase(location)
	if err != nil {
		return Settings{}, err
	}
	personal, err := read(filepath.Join(base, "quack", "config.toml"), true, false)
	if err != nil {
		return Settings{}, err
	}
	if location.Project != nil {
		value := *location.Project
		location.Project = &value
	}
	return Settings{
		location: location,
		personal: personal,
		valid:    true,
	}, nil
}

func configBase(location Location) (string, error) {
	if !filepath.IsAbs(location.Dir) || !filepath.IsAbs(location.Home) {
		return "", fmt.Errorf("configuration requires absolute working and home directories")
	}
	base := location.XDGConfigHome
	if base == "" {
		base = filepath.Join(location.Home, ".config")
	}
	if !filepath.IsAbs(base) {
		return "", Diagnostic{
			File:    "XDG_CONFIG_HOME",
			Message: "must be an absolute path",
		}
	}
	return base, nil
}

// Resolve chooses an explicit root, otherwise the nearest ancestor with .quack,
// otherwise one matching personal mapping. Multiple mappings fail even when
// their paths agree. Selected projects must contain .quack/config.toml; absence
// of any project is valid. Whole-package regex scopes select declarations.
// Relative paths use their declaring file's directory, except explicit roots
// which use Location.Dir. Only ~ and ~/ expand using Location.Home.
// No environment variables or shell syntax expand. Resolve creates no files.
// On failure the selection can contain preferences, warnings, and declarations
// collected so far. Callers must handle the error before using those declarations.
func (s Settings) Resolve(pkg string) (Selection, error) {
	result := Selection{
		GroupNamespaces: true,
		Warnings:        append([]Diagnostic{}, s.personal.warnings...),
	}
	if !s.valid {
		return result, fmt.Errorf("configuration has not been loaded")
	}
	if v := s.personal.doc.UI.ShowData; v != nil {
		result.ShowData = *v
	}
	if v := s.personal.doc.UI.GroupNamespaces; v != nil {
		result.GroupNamespaces = *v
	}
	root, origin := "", "--project"
	var err error
	if s.location.Project != nil {
		if *s.location.Project == "" {
			return result, Diagnostic{
				File:    origin,
				Message: "project root must be nonempty",
			}
		}
		root, err = expand(*s.location.Project, s.location.Dir, s.location.Home)
	} else {
		for dir := s.location.Dir; ; dir = filepath.Dir(dir) {
			_, statErr := os.Lstat(filepath.Join(dir, ".quack"))
			if statErr == nil {
				root = dir
				origin = filepath.Join(dir, ".quack")
				break
			}
			if !errors.Is(statErr, os.ErrNotExist) {
				return result, statErr
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
		if root == "" {
			matched := -1
			for i, entry := range s.personal.doc.Projects {
				pattern, _ := appPattern(entry.App)
				if !pattern.MatchString(pkg) {
					continue
				}
				if matched >= 0 {
					return result, Diagnostic{
						File:    s.personal.path,
						Field:   fmt.Sprintf("projects[%d], projects[%d]", matched, i),
						Message: fmt.Sprintf("multiple project mappings match app %q", pkg),
					}
				}
				matched = i
			}
			if matched >= 0 {
				origin = fmt.Sprintf("%s: projects[%d].path", s.personal.path, matched)
				root, err = expand(s.personal.doc.Projects[matched].Path, filepath.Dir(s.personal.path), s.location.Home)
			}
		}
	}
	if err != nil {
		return result, Diagnostic{
			File:    origin,
			Message: err.Error(),
		}
	}
	sources := []source{
		s.personal,
	}
	if root != "" {
		info, statErr := os.Stat(root)
		if statErr != nil {
			return result, Diagnostic{
				File:    origin,
				Message: statErr.Error(),
			}
		}
		real, realErr := filepath.EvalSymlinks(root)
		if realErr != nil {
			return result, realErr
		}
		if !info.IsDir() || filepath.Base(root) == ".quack" || filepath.Base(real) == ".quack" {
			return result, Diagnostic{
				File:    origin,
				Message: "select the project root containing .quack/config.toml",
			}
		}
		selected, readErr := read(filepath.Join(root, ".quack", "config.toml"), false, true)
		if readErr != nil {
			return result, fmt.Errorf("%s: %w", origin, readErr)
		}
		sources = append(sources, selected)
		result.ProjectRoot = root
		result.Warnings = append(result.Warnings, selected.warnings...)
	}
	for _, file := range sources {
		for i, entry := range file.doc.Recipes {
			pattern, _ := appPattern(entry.App)
			if !pattern.MatchString(pkg) {
				continue
			}
			declaration := RecipeFiles{
				Source:   fmt.Sprintf("%s: recipes[%d]", file.path, i),
				Root:     filepath.Dir(file.path),
				Patterns: []string{},
			}
			for _, path := range entry.Files {
				resolved, pathErr := expand(path, filepath.Dir(file.path), s.location.Home)
				if pathErr != nil {
					return result, Diagnostic{
						File:    file.path,
						Field:   fmt.Sprintf("recipes[%d].files", i),
						Message: pathErr.Error(),
					}
				}
				declaration.Patterns = append(declaration.Patterns, resolved)
			}
			result.Recipes = append(result.Recipes, declaration)
		}
	}
	return result, nil
}

func expand(path string, base string, home string) (string, error) {
	switch {
	case path == "~":
		return home, nil
	case strings.HasPrefix(path, "~/"):
		return filepath.Join(home, path[2:]), nil
	case strings.HasPrefix(path, "~"):
		return "", fmt.Errorf("unsupported home expansion; use ~ or ~/")
	case filepath.IsAbs(path):
		return filepath.Clean(path), nil
	default:
		return filepath.Join(base, path), nil
	}
}

func appPattern(pattern string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, fmt.Errorf("empty pattern")
	}
	return regexp.Compile("^(?:" + pattern + ")$")
}

func read(path string, personal bool, required bool) (source, error) {
	file := source{
		path: path,
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && !required {
		return file, nil
	}
	if err != nil {
		return file, Diagnostic{
			File:    path,
			Message: err.Error(),
		}
	}
	err = toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&file.doc)
	var unknown *toml.StrictMissingError
	if errors.As(err, &unknown) {
		for _, problem := range unknown.Errors {
			row, column := problem.Position()
			file.warnings = append(file.warnings, Diagnostic{
				File:    path,
				Field:   strings.Join(problem.Key(), "."),
				Line:    row,
				Column:  column,
				Message: "unknown key",
			})
		}
		// Decode again without strictness so known fields survive unknown-key warnings.
		file.doc = document{}
		err = toml.Unmarshal(data, &file.doc)
	}
	if err != nil {
		diagnostic := Diagnostic{
			File:    path,
			Message: "invalid TOML or field type",
		}
		var decode *toml.DecodeError
		if errors.As(err, &decode) {
			diagnostic.Line, diagnostic.Column = decode.Position()
			diagnostic.Field = strings.Join(decode.Key(), ".")
		}
		return file, diagnostic
	}
	var keys map[string]any
	if err := toml.Unmarshal(data, &keys); err != nil {
		return file, err
	}
	if !personal {
		for _, key := range []string{
			"ui",
			"projects",
		} {
			if _, ok := keys[key]; ok {
				return file, Diagnostic{
					File:    path,
					Field:   key,
					Message: "section is personal-only",
				}
			}
		}
	}
	for i, entry := range file.doc.Recipes {
		field := fmt.Sprintf("recipes[%d]", i)
		if _, err := appPattern(entry.App); err != nil {
			return file, Diagnostic{
				File:    path,
				Field:   field + ".app",
				Message: "invalid whole-package regex",
			}
		}
		if entry.Files == nil {
			return file, Diagnostic{
				File:    path,
				Field:   field + ".files",
				Message: "must be a string array",
			}
		}
		for _, pattern := range entry.Files {
			if pattern == "" {
				return file, Diagnostic{
					File:    path,
					Field:   field + ".files",
					Message: "file pattern must be nonempty",
				}
			}
			if strings.HasPrefix(pattern, "~") && pattern != "~" && !strings.HasPrefix(pattern, "~/") {
				return file, Diagnostic{
					File:    path,
					Field:   field + ".files",
					Message: "unsupported home expansion; use ~ or ~/",
				}
			}
			if !validGlob(pattern) {
				return file, Diagnostic{
					File:    path,
					Field:   field + ".files",
					Message: "invalid file glob",
				}
			}
		}
	}
	for i, entry := range file.doc.Projects {
		field := fmt.Sprintf("projects[%d]", i)
		if _, err := appPattern(entry.App); err != nil {
			return file, Diagnostic{
				File:    path,
				Field:   field + ".app",
				Message: "invalid whole-package regex",
			}
		}
		if entry.Path == "" {
			return file, Diagnostic{
				File:    path,
				Field:   field + ".path",
				Message: "must be nonempty",
			}
		}
		if strings.HasPrefix(entry.Path, "~") && entry.Path != "~" && !strings.HasPrefix(entry.Path, "~/") {
			return file, Diagnostic{
				File:    path,
				Field:   field + ".path",
				Message: "unsupported home expansion; use ~ or ~/",
			}
		}
	}
	return file, nil
}

// Match may stop before a malformed suffix when an earlier chunk cannot match.
// Validate each character class and escape independently of any candidate path.
func validGlob(pattern string) bool {
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '\\':
			i++
			if i == len(pattern) {
				return false
			}
		case '[':
			end := i + 1
			for end < len(pattern) && pattern[end] != ']' {
				if pattern[end] == '\\' {
					end++
				}
				end++
			}
			if end >= len(pattern) {
				return false
			}
			if _, err := filepath.Match(pattern[i:end+1], ""); err != nil {
				return false
			}
			i = end
		}
	}
	return true
}
