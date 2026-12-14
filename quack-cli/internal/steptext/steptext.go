// Package steptext renders recipe steps as text for plain output and the TUI.
package steptext

import (
	"fmt"
	"strings"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
)

// Indentation prefixes text that belongs to a step.
const Indentation = "    "

// Line joins a step's symbol, "kind: label" and details, indenting continuation lines.
func Line(symbol string, started domain.StepStarted, details ...string) string {
	parts := append([]string{fmt.Sprintf("%s: %s", started.Kind, started.Label)}, details...)
	return symbol + " " + strings.ReplaceAll(strings.Join(parts, " · "), "\n", "\n"+Indentation)
}

// Finished returns a finished step's line and, for a failed command, its indented stderr.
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
