package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/duckduckgo/android-quack/quack-cli/internal/config"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/recipe"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
)

type presentation struct {
	stdout io.Writer
	stderr io.Writer
	jsonl  bool
	color  bool // Colors human output on stderr.
}

func (p presentation) text(kind string, text string) int {
	var err error
	if p.jsonl {
		err = writeJSON(p.stdout, struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}{
			kind,
			text,
		})
	} else {
		_, err = io.WriteString(p.stdout, text)
	}
	if err != nil {
		return p.fail("presentation", err, 1)
	}
	return 0
}

type argumentProblemOutput struct {
	Code      domain.ErrorCategory  `json:"code"`
	Parameter string                `json:"parameter,omitempty"`
	Field     string                `json:"field,omitempty"`
	Variable  string                `json:"variable,omitempty"`
	Source    domain.ArgumentSource `json:"source,omitempty"`
}

type diagnosticOutput struct {
	Type     string                  `json:"type"`
	Level    string                  `json:"level"`
	Code     string                  `json:"code"`
	Message  string                  `json:"message"`
	Problems []argumentProblemOutput `json:"problems,omitempty"`
	File     string                  `json:"file,omitempty"`
	Field    string                  `json:"field,omitempty"`
	Line     int                     `json:"line,omitempty"`
	Column   int                     `json:"column,omitempty"`
}

func (p presentation) diagnostic(level string, code string, err error) error {
	if !p.jsonl {
		_, writeErr := fmt.Fprintf(p.stderr, "%s: %s\n", level, diagnostic(err))
		return writeErr
	}
	output := diagnosticOutput{
		Type:    "diagnostic",
		Level:   level,
		Code:    code,
		Message: diagnostic(err),
	}
	var arguments *domain.ArgumentError
	if errors.As(err, &arguments) {
		for _, problem := range arguments.Problems {
			output.Problems = append(output.Problems, argumentProblemOutput{
				problem.Category,
				problem.Parameter,
				problem.Field,
				problem.Variable,
				problem.Source,
			})
		}
	}
	var configuration config.Diagnostic
	var declaration *recipe.Diagnostic
	if errors.As(err, &declaration) {
		output.File = declaration.File
		output.Line = declaration.Line
		output.Column = declaration.Column
	}
	if errors.As(err, &configuration) {
		output.File = configuration.File
		output.Field = configuration.Field
		output.Line = configuration.Line
		output.Column = configuration.Column
	}
	return writeJSON(p.stderr, output)
}

func (p presentation) fail(code string, err error, status int) int {
	var target *domain.TargetError
	var catalog *domain.CatalogError
	var capability *domain.CapabilityError
	var arguments *domain.ArgumentError
	var configuration config.Diagnostic
	var declaration *recipe.Diagnostic
	switch {
	case errors.As(err, &target):
		code = string(target.Code)
	case errors.As(err, &catalog):
		code = string(catalog.Code)
	case errors.As(err, &capability):
		code = string(capability.Code)
		if _, requestError := err.(*domain.CapabilityError); requestError {
			status = 2
		}
	case errors.As(err, &arguments):
		code = "arguments"
	case errors.As(err, &configuration):
		code = "configuration"
	case errors.As(err, &declaration):
		code = "recipe_discovery"
	case errors.Is(err, context.Canceled):
		code = "canceled"
		status = 130
	case errors.Is(err, context.DeadlineExceeded):
		code = "timeout"
	}
	if writeErr := p.diagnostic("error", code, err); writeErr != nil {
		return 1
	}
	return status
}

func (p presentation) failArguments(problems []domain.ArgumentProblem, status int) int {
	for _, problem := range problems {
		if p.jsonl {
			output := diagnosticOutput{
				Type:    "diagnostic",
				Level:   "error",
				Code:    string(problem.Category),
				Message: argumentDiagnostic(problem),
				Problems: []argumentProblemOutput{
					{
						problem.Category,
						problem.Parameter,
						problem.Field,
						problem.Variable,
						problem.Source,
					},
				},
			}
			if err := writeJSON(p.stderr, output); err != nil {
				return 1
			}
		} else if _, err := fmt.Fprintln(p.stderr, "error:", argumentDiagnostic(problem)); err != nil {
			return 1
		}
	}
	return status
}

func (p presentation) devices(devices []domain.Device) error {
	slices.SortFunc(devices, func(a domain.Device, b domain.Device) int {
		return strings.Compare(a.Serial, b.Serial)
	})
	if p.jsonl {
		output := make([]deviceOutput, 0, len(devices))
		for _, d := range devices {
			packages := append([]string{}, d.Packages...)
			slices.Sort(packages)
			output = append(output, deviceOutput{
				d.Serial,
				d.State,
				d.Model,
				packages,
				d.Problem,
			})
		}
		return writeJSON(p.stdout, struct {
			Type    string         `json:"type"`
			Devices []deviceOutput `json:"devices"`
		}{
			"devices",
			output,
		})
	}
	if len(devices) == 0 {
		_, err := fmt.Fprintln(p.stdout, "No devices found.")
		return err
	}
	for _, d := range devices {
		if _, err := fmt.Fprintf(p.stdout, "%s\t%s\t%s\n", d.Serial, d.State, d.Model); err != nil {
			return err
		}
		if d.Problem != "" {
			if _, err := fmt.Fprintf(p.stdout, "  problem: %s\n", d.Problem); err != nil {
				return err
			}
		}
		packages := slices.Clone(d.Packages)
		slices.Sort(packages)
		for _, pkg := range packages {
			if _, err := fmt.Fprintf(p.stdout, "  %s\n", pkg); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p presentation) catalog(target domain.Target, catalog domain.Catalog, kind domain.CapabilityKind, filter string) error {
	capabilities := []domain.Capability{}
	for _, capability := range catalog.All() {
		if kind != "" && capability.ID().Kind() != kind {
			continue
		}
		if !strings.Contains(strings.ToLower(capability.ID().Name()+"\n"+capability.Description()), strings.ToLower(filter)) {
			continue
		}
		capabilities = append(capabilities, capability)
	}
	selected, err := domain.NewCatalog(capabilities)
	if err != nil {
		return err
	}
	if p.jsonl {
		return writeCatalog(p.stdout, target, selected)
	}
	if _, err := fmt.Fprintf(p.stdout, "Device %s, app %s\n", target.Serial, target.Package); err != nil {
		return err
	}
	if len(capabilities) == 0 {
		_, err := fmt.Fprintln(p.stdout, "No capabilities match.")
		return err
	}
	for _, capability := range capabilities {
		if _, err := fmt.Fprintf(
			p.stdout,
			"%s %s\n  %s\n",
			capability.ID().Kind(),
			capability.ID().Name(),
			capability.Description(),
		); err != nil {
			return err
		}
		for _, param := range capability.Parameters() {
			presence := "optional"
			if param.Required() {
				presence = "required"
			}
			if _, err := fmt.Fprintf(p.stdout, "  %s <%s> %s", param.Name(), param.Kind(), presence); err != nil {
				return err
			}
			if param.Default().Present() {
				if _, err := fmt.Fprintf(p.stdout, " default=%s", valueText(param.Default())); err != nil {
					return err
				}
			}
			if param.Environment() != "" {
				if _, err := fmt.Fprintf(p.stdout, " env=%s", param.Environment()); err != nil {
					return err
				}
			}
			if _, err := fmt.Fprintln(p.stdout); err != nil {
				return err
			}
			if param.Description() != "" {
				if _, err := fmt.Fprintf(p.stdout, "    %s\n", param.Description()); err != nil {
					return err
				}
			}
			if len(param.Choices()) != 0 {
				if _, err := fmt.Fprintf(p.stdout, "    choices=%s\n", jsonText(param.Choices())); err != nil {
					return err
				}
			}
			if len(param.Hints()) != 0 {
				if _, err := fmt.Fprintf(p.stdout, "    hints=%s\n", jsonText(param.Hints())); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func jsonText(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}

func valueText(value domain.Value) string {
	return jsonText(defaultValue(value))
}

// invocation reports the resolved invocation as a JSON Lines event. Human output omits it.
func (p presentation) invocation(invocation domain.PreparedInvocation) error {
	if !p.jsonl {
		return nil
	}
	arguments := map[string]any{}
	resolved := invocation.Arguments()
	for _, param := range invocation.Capability().Parameters() {
		argument := resolved[param.Name()]
		if !argument.Value.Present() {
			continue
		}
		value := defaultValue(argument.Value)
		if argument.EnvironmentDerived || argument.Source == domain.EnvironmentSource {
			value = "***"
		}
		arguments[param.Name()] = value
	}
	return writeJSON(p.stdout, struct {
		Type      string                `json:"type"`
		Device    string                `json:"device"`
		App       string                `json:"app"`
		Kind      domain.CapabilityKind `json:"kind"`
		Name      string                `json:"name"`
		Arguments map[string]any        `json:"arguments"`
	}{
		"invocation",
		invocation.Target().Serial,
		invocation.Target().Package,
		invocation.Capability().ID().Kind(),
		invocation.Capability().ID().Name(),
		arguments,
	})
}

func (p presentation) runAction(ctx context.Context, app runner.Runner, request domain.Invocation, env map[string]string) int {
	prepared, err := app.Prepare(ctx, request, env)
	if err != nil {
		return p.fail("preparation", err, 1)
	}
	if err := p.invocation(prepared.Invocation()); err != nil {
		return p.fail("presentation", err, 1)
	}
	events := &runEvents{presentation: p}
	outcome, err := app.Run(ctx, prepared, events.write)
	if err != nil {
		return p.fail("execution", err, 1)
	}
	if p.jsonl {
		err = writeJSON(p.stdout, struct {
			Type string `json:"type"`
			domain.Outcome
		}{
			"outcome",
			outcome,
		})
	} else {
		_, err = fmt.Fprintf(p.stdout, "%s [%s]: %s\n", outcome.Status, outcome.Remote, outcome.Message)
		if err == nil && outcome.Code != "" {
			_, err = fmt.Fprintln(p.stdout, "code:", outcome.Code)
		}
		if err == nil && outcome.Data != nil {
			_, err = fmt.Fprintln(p.stdout, string(outcome.Data))
		}
	}
	if err != nil {
		return p.fail("presentation", err, 1)
	}
	if outcome.Status == domain.RunCanceled && errors.Is(outcome.Cause, context.Canceled) {
		return 130
	}
	if outcome.Status != domain.RunOK {
		return 1
	}
	return 0
}

// runEvents renders one run's event stream. Human output goes to stderr and
// remembers the running step, so its finish line repeats the label and action
// logs inside it are indented.
type runEvents struct {
	presentation
	running *domain.StepStarted
}

const stepIndent = "    "

func (r *runEvents) write(event domain.Event) error {
	switch event := event.(type) {
	case domain.Log:
		if r.jsonl {
			return writeJSON(r.stdout, struct {
				Type string `json:"type"`
				domain.Log
			}{
				"log",
				event,
			})
		}
		text := event.Message
		if event.Data != nil {
			text += "\n" + string(event.Data)
		}
		if r.running != nil {
			text = indent(text)
		}
		_, err := fmt.Fprintln(r.stderr, text)
		return err
	case domain.StepStarted:
		r.running = &event
		if r.jsonl {
			return writeJSON(r.stdout, struct {
				Type  string `json:"type"`
				State string `json:"state"`
				domain.StepStarted
			}{
				"step",
				"started",
				event,
			})
		}
		_, err := fmt.Fprintf(r.stderr, "→ %s: %s\n", event.Kind, event.Label)
		return err
	case domain.StepFinished:
		started := domain.StepStarted{Step: event.Step}
		if r.running != nil && r.running.Step == event.Step {
			started = *r.running
		}
		r.running = nil
		if r.jsonl {
			return writeJSON(r.stdout, struct {
				Type       string                `json:"type"`
				State      string                `json:"state"`
				Step       domain.StepID         `json:"id"`
				Status     domain.StepStatus     `json:"status"`
				DurationMS int64                 `json:"duration_ms"`
				Code       string                `json:"code,omitempty"`
				Message    string                `json:"message,omitempty"`
				Data       json.RawMessage       `json:"data,omitempty"`
				Command    *domain.CommandResult `json:"command,omitempty"`
			}{
				"step",
				"finished",
				event.Step,
				event.Status,
				event.Duration.Milliseconds(),
				event.Code,
				event.Message,
				event.Data,
				event.Command,
			})
		}
		line, details := finishedText(started, event)
		if r.color && event.Status == domain.StepFailed {
			line = red(line)
		}
		if details != "" {
			line += "\n" + details
		}
		_, err := fmt.Fprintln(r.stderr, line)
		return err
	}
	return nil
}

// finishedText renders a finished step as its line and, for a failed command,
// the command's standard error indented beneath. Details is empty when there is
// nothing beneath the line.
func finishedText(started domain.StepStarted, finished domain.StepFinished) (line string, details string) {
	parts := []string{fmt.Sprintf("%s: %s", started.Kind, started.Label)}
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
	// A multi-line message continues indented, like the output beneath it.
	line = symbol + " " + strings.ReplaceAll(strings.Join(parts, " · "), "\n", "\n"+stepIndent)
	if finished.Command != nil {
		if stderr := strings.TrimRight(finished.Command.Stderr, "\n"); stderr != "" {
			details = indent(stderr)
		}
	}
	return line, details
}

// red colors each line on its own, so a terminal resets the color before every newline.
func red(text string) string {
	return "\x1b[31m" + strings.ReplaceAll(text, "\n", "\x1b[0m\n\x1b[31m") + "\x1b[0m"
}

func indent(text string) string {
	return stepIndent + strings.ReplaceAll(text, "\n", "\n"+stepIndent)
}
