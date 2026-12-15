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
		parts = append(parts, "error["+finished.Code+"]: "+finished.Message)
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

// Tone is how strongly a run line asks for attention.
type Tone int

const (
	// Normal is a line that needs no attention, such as a step that started.
	Normal Tone = iota
	// Success is a step or run that succeeded.
	Success
	// Warning is a failure the run survived or a cancellation.
	Warning
	// Error is the failure that ended the run.
	Error
)

// FinishedTone is a finished step's tone before the run ends. A failed step is
// a Warning because the recipe may still catch it. Callers show the step that
// the outcome names as an Error.
func FinishedTone(status domain.StepStatus) Tone {
	if status == domain.StepOK {
		return Success
	}
	return Warning
}

// OutcomeTone is the tone of a run that ended with status.
func OutcomeTone(status domain.RunStatus) Tone {
	switch status {
	case domain.RunOK:
		return Success
	case domain.RunCanceled:
		return Warning
	}
	return Error
}

// StepExplains reports whether failed is the step failure that ended the run
// with outcome, so that the step's line already gave the outcome's message and
// code.
func StepExplains(failed domain.StepFinished, outcome domain.Outcome) bool {
	return outcome.Status != domain.RunOK && failed.Status == domain.StepFailed && failed.Step != 0 &&
		failed.Step == outcome.Step && failed.Message == outcome.Message && failed.Code == outcome.Code
}

// OutcomeLine is the line that ends a run. When explained, a step line already
// gave the reason for the failure, see StepExplains, and the line reads only
// "failed".
func OutcomeLine(outcome domain.Outcome, explained bool) string {
	var line string
	switch {
	case outcome.Status == domain.RunOK:
		line = outcome.Message
		if line == "" {
			line = "done"
		}
	case explained:
		line = "failed"
	default:
		line = string(outcome.Status)
		if outcome.Code != "" {
			line += "[" + outcome.Code + "]"
		}
		if outcome.Message != "" {
			line += ": " + outcome.Message
		}
	}
	if outcome.Request == domain.RequestUnanswered {
		line += " · the app may have run the action"
	}
	return line
}

// Indent prefixes every line of text with Indentation.
func Indent(text string) string {
	return Indentation + strings.ReplaceAll(text, "\n", "\n"+Indentation)
}
