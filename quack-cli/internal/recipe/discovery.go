// Package recipe discovers and executes synchronous TypeScript recipes with Goja.
// Programs own compiled source snapshots. Each root run owns an isolated runtime.
package recipe

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
	"github.com/duckduckgo/android-quack/quack-cli/internal/config"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
)

// Diagnostic identifies a declaration, module, or runtime failure with source context.
// Cause retains shared validation problems for errors.As.
type Diagnostic struct {
	File    string
	Line    int
	Column  int
	Source  string
	Message string
	Cause   error
}

// Error returns the source position and failure description.
func (d *Diagnostic) Error() string {
	source := d.File
	if source == "" {
		source = d.Source
	}
	if d.Line > 0 {
		source += fmt.Sprintf(":%d:%d", d.Line, d.Column)
	}
	message := d.Message
	if d.Cause != nil {
		message += ": " + d.Cause.Error()
	}
	if source == "" {
		return message
	}
	return source + ": " + message
}

// Unwrap returns the underlying declaration or runtime failure.
func (d *Diagnostic) Unwrap() error { return d.Cause }

// Load bundles selected TypeScript sources and retains their compiled programs.
// Imported code is included in this immutable snapshot. Each run initializes a
// fresh runtime from the snapshot; source edits require loading a new Program.
// Module initialization collects validated declarations with helpers forbidden. Any
// failure returns a nil program. Loading is bounded by ctx and a five-second budget.
// No interpreter or JavaScript executable is required.
func Load(ctx context.Context, declarations []config.RecipeFiles) (*Program, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	files, err := sourceFiles(ctx, declarations)
	if err != nil {
		return nil, err
	}
	program := &Program{valid: true, files: files}
	for _, path := range files {
		compiled, err := compileModule(ctx, path)
		if err != nil {
			return nil, err
		}
		program.modules = append(program.modules, compiled)
	}
	session, err := program.newSession(ctx, runner.RecipeEnvironment{})
	if err != nil {
		return nil, err
	}
	defer session.Close()
	definitions := make([]domain.Capability, 0, len(session.recipes))
	for _, name := range session.order {
		definitions = append(definitions, session.recipes[name].capability)
	}
	program.catalog, err = domain.NewCatalog(definitions)
	if err != nil {
		return nil, &Diagnostic{Message: "invalid recipe catalog", Cause: err}
	}
	return program, nil
}

// Program owns the validated catalog and immutable compiled modules.
// Separate calls to Start create independent runtimes. Its zero value is invalid.
type Program struct {
	valid   bool
	catalog domain.Catalog
	files   []string
	modules []*goja.Program
}

// Catalog returns the validated catalog, or an empty catalog for a nil Program.
func (p *Program) Catalog() domain.Catalog {
	if p == nil {
		return domain.Catalog{}
	}
	return p.catalog
}

func sourceFiles(ctx context.Context, declarations []config.RecipeFiles) ([]string, error) {
	var files []string
	seen := map[string]bool{}
	for _, declaration := range declarations {
		for _, pattern := range declaration.Patterns {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			matches, err := filepath.Glob(pattern)
			if err != nil {
				return nil, &Diagnostic{Source: declaration.Source, Message: "invalid recipe file pattern", Cause: err}
			}
			if len(matches) == 0 {
				return nil, &Diagnostic{Source: declaration.Source, Message: fmt.Sprintf("recipe pattern %q matches no files", pattern)}
			}
			for _, match := range matches {
				path, err := filepath.EvalSymlinks(match)
				if err != nil {
					return nil, &Diagnostic{Source: declaration.Source, File: match, Message: "cannot resolve recipe source", Cause: err}
				}
				path, err = filepath.Abs(path)
				if err != nil {
					return nil, err
				}
				info, err := os.Stat(path)
				if err != nil {
					return nil, err
				}
				if !info.Mode().IsRegular() {
					return nil, &Diagnostic{Source: declaration.Source, File: path, Message: "recipe source must be a regular file"}
				}
				if strings.HasSuffix(path, ".d.ts") {
					continue
				}
				if filepath.Ext(path) != ".ts" {
					return nil, &Diagnostic{File: path, Message: "recipe source must be TypeScript (.ts)"}
				}
				if !seen[path] {
					contents, err := os.ReadFile(path)
					if err != nil {
						return nil, err
					}
					if !utf8.Valid(contents) {
						return nil, &Diagnostic{File: path, Message: "recipe source must be valid UTF-8"}
					}
					files = append(files, path)
					seen[path] = true
				}
			}
		}
	}
	return files, nil
}
