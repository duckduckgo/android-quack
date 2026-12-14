// Package steptext composes the unstyled text that people read for recipe steps. Plain run
// output and the TUI both use it, so a step reads the same in each.
package steptext

import (
	"fmt"
	"strings"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
)

// Indentation is the prefix of text that belongs to a step: logs while it runs and the output
// beneath its finished line.
const Indentation = "    "

// Line renders a step line as the symbol, "kind: label" and any details, separated by " · ".
// A multi-line label or detail continues indented within the line.
func Line(symbol string, started domain.StepStarted, details ...string) string {
	parts := append([]string{fmt.Sprintf("%s: %s", started.Kind, started.Label)}, details...)
	return symbol + " " + strings.ReplaceAll(strings.Join(parts, " · "), "\n", "\n"+Indentation)
}

// Finished renders a finished step as its line and, for a failed command, the command's
// standard error indented beneath. Details is empty when there is nothing beneath the line.
func Finished(started domain.StepStarted, finished domain.StepFinished) (line string, details string) {
	var parts []string
	symbol := "✗"
	switch {
	case finished.Status == domain.StepOK:
		symbol = "✓"
		if finished.Message != "" {
			parts = append(parts, finished.Message)
		}
	case finished.Status == domain.StepCanceled:
		symbol = "⊘"
		parts = append(parts, "canceled")
	case finished.Command != nil:
		parts = append(parts, fmt.Sprintf("exit %d", finished.Command.ExitCode))
	default:
		parts = append(parts, finished.Code+": "+finished.Message)
	}
	parts = append(parts, domain.ShortDuration(finished.Duration))
	line = Line(symbol, started, parts...)
	if finished.Command != nil {
		if stderr := strings.TrimRight(finished.Command.Stderr, "\n"); stderr != "" {
			details = Indent(stderr)
		}
	}
	return line, details
}

// Indent prefixes every line of text with Indentation.
func Indent(text string) string {
	return Indentation + strings.ReplaceAll(text, "\n", "\n"+Indentation)
}
