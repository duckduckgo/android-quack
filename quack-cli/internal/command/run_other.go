//go:build !darwin && !linux

// Package command rejects host commands where descendant containment is unavailable.
package command

import (
	"context"
	"errors"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"strings"
	"unicode/utf8"
)

// Run rejects host commands before launch on platforms without process containment.
func Run(ctx context.Context, text string, cwd string, environment map[string]string) (domain.CommandResult, error) {
	return domain.CommandResult{}, errors.New("host commands require process-group containment on macOS or Linux")
}

// ValidText reports whether text is valid UTF-8 without NUL. Empty text is valid;
// shell syntax is not validated.
func ValidText(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsRune(text, 0)
}
