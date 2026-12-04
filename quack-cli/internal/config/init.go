package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"
)

// Initialization identifies the configuration and each successfully processed file.
// Path and Created describe config.toml. Files are ordered configuration first.
type Initialization struct {
	Path    string
	Created bool
	Files   []InitializationFile
}

// InitializationFile reports creation, an appended configuration reference, or
// preservation when both Created and Updated are false.
type InitializationFile struct {
	Path    string
	Created bool
	Updated bool
}

// Initialize creates config.toml, recipes.ts, and quack.d.ts using the supplied
// starter and editorTypes bytes. Project initialization uses Location.Project or
// Location.Dir without ancestor lookup. Personal initialization uses Load's
// XDG/home path and requires Location.Project to be nil.
//
// Existing config.toml is validated before any files change. A missing universal
// recipes.ts reference is appended without rewriting existing bytes. Existing
// recipe files and editor declarations are preserved. Symlinks to regular files
// are accepted; other existing file kinds fail. New files are published complete and exclusively.
// Concurrent calls coordinate through the configuration directory. Errors can
// leave directories and completed files; Files reports the completed operations.
// An append error can also leave a partial reference in an existing config.toml.
// Initialize blocks while acquiring locks and has no cancellation input.
func Initialize(location Location, personal bool, starter string, editorTypes string) (Initialization, error) {
	base, err := configBase(location)
	if err != nil {
		return Initialization{}, err
	}
	path := filepath.Join(base, "quack", "config.toml")
	text := "[ui]\nshow-data = false\ngroup-namespaces = true\n"
	if personal {
		if location.Project != nil {
			return Initialization{}, Diagnostic{
				File:    "--project",
				Message: "cannot select a project for personal initialization",
			}
		}
	} else {
		root := filepath.Clean(location.Dir)
		if location.Project != nil {
			if *location.Project == "" {
				return Initialization{}, Diagnostic{
					File:    "--project",
					Message: "project root must be nonempty",
				}
			}
			root, err = expand(*location.Project, location.Dir, location.Home)
			if err != nil {
				return Initialization{}, Diagnostic{
					File:    "--project",
					Message: err.Error(),
				}
			}
		}
		real, err := filepath.EvalSymlinks(root)
		if err != nil {
			return Initialization{}, Diagnostic{
				File:    root,
				Message: err.Error(),
			}
		}
		info, err := os.Stat(root)
		if err != nil {
			return Initialization{}, Diagnostic{
				File:    root,
				Message: err.Error(),
			}
		}
		if !info.IsDir() || filepath.Base(root) == ".quack" || filepath.Base(real) == ".quack" {
			return Initialization{}, Diagnostic{
				File:    root,
				Message: "select the project root containing .quack/config.toml",
			}
		}
		path = filepath.Join(root, ".quack", "config.toml")
		text = "# Project configuration.\n"
	}
	result := Initialization{
		Path: path,
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return result, fmt.Errorf("%s: %w", path, err)
	}
	directory, err := os.Open(filepath.Dir(path))
	if err != nil {
		return result, fmt.Errorf("%s: %w", path, err)
	}
	defer directory.Close()
	// Lock the shared directory so aliases use the same lock without a lock file.
	if err := syscall.Flock(int(directory.Fd()), syscall.LOCK_EX); err != nil {
		return result, fmt.Errorf("%s: %w", path, err)
	}
	// Closing the file also releases the lock, so an unlock failure is harmless.
	defer func() { _ = syscall.Flock(int(directory.Fd()), syscall.LOCK_UN) }()
	exists, err := existingConfig(path)
	if err != nil {
		return result, err
	}
	reference := "\n[[recipes]]\napp = '.*'\nfiles = ['recipes.ts']\n"
	configFile := InitializationFile{
		Path: path,
	}
	if exists {
		// Different configuration directories can link to the same TOML file.
		existing, err := os.Open(path)
		if err != nil {
			return result, fmt.Errorf("%s: %w", path, err)
		}
		defer existing.Close()
		if err := syscall.Flock(int(existing.Fd()), syscall.LOCK_EX); err != nil {
			return result, fmt.Errorf("%s: %w", path, err)
		}
		defer func() { _ = syscall.Flock(int(existing.Fd()), syscall.LOCK_UN) }()
		current, err := read(path, personal, true)
		if err != nil {
			return result, err
		}
		referenced := false
		for _, entry := range current.doc.Recipes {
			if entry.App == ".*" && slices.Contains(entry.Files, "recipes.ts") {
				referenced = true
				break
			}
		}
		if !referenced {
			file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
			if err != nil {
				return result, fmt.Errorf("%s: %w", path, err)
			}
			_, writeErr := file.WriteString(reference)
			closeErr := file.Close()
			if err := errors.Join(writeErr, closeErr); err != nil {
				return result, fmt.Errorf("%s: %w", path, err)
			}
			configFile.Updated = true
		}
	} else {
		configFile.Created, err = publish(path, text+reference)
		if err != nil {
			return result, err
		}
	}
	result.Created = configFile.Created
	result.Files = append(result.Files, configFile)
	for _, asset := range []struct {
		name string
		text string
	}{
		{
			name: "recipes.ts",
			text: starter,
		},
		{
			name: "quack.d.ts",
			text: editorTypes,
		},
	} {
		assetPath := filepath.Join(filepath.Dir(path), asset.name)
		created, err := publish(assetPath, asset.text)
		if err != nil {
			return result, err
		}
		result.Files = append(result.Files, InitializationFile{
			Path:    assetPath,
			Created: created,
		})
	}
	return result, nil
}

func publish(path string, text string) (bool, error) {
	if exists, err := existingConfig(path); exists || err != nil {
		return false, err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".init-*")
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(text)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	// A hard link publishes complete bytes without replacing an existing path.
	if err := os.Link(file.Name(), path); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return false, fmt.Errorf("%s: %w", path, err)
		}
		if exists, checkErr := existingConfig(path); exists || checkErr != nil {
			return false, checkErr
		}
		return false, fmt.Errorf("%s: %w", path, err)
	}
	return true, nil
}

func existingConfig(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return false, Diagnostic{
			File:    path,
			Message: "configuration must be a regular file",
		}
	}
	return true, nil
}
