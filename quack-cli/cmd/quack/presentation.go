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

func (p presentation) invocation(invocation domain.PreparedInvocation) error {
	arguments := map[string]any{}
	parts := []string{
		"run",
		"--device",
		invocation.Target().Serial,
		"--app",
		invocation.Target().Package,
		"--kind",
		string(invocation.Capability().ID().Kind()),
		invocation.Capability().ID().Name(),
	}
	resolved := invocation.Arguments()
	for _, param := range invocation.Capability().Parameters() {
		argument := resolved[param.Name()]
		if !argument.Value.Present() {
			continue
		}
		value := defaultValue(argument.Value)
		text := valueText(argument.Value)
		if scalar, ok := argument.Value.AsString(); ok {
			text = scalar
		}
		if argument.EnvironmentDerived || argument.Source == domain.EnvironmentSource {
			value = "***"
			text = "***"
		}
		arguments[param.Name()] = value
		// Shell quoting alone does not prevent Quack from expanding a replayed value.
		text = strings.ReplaceAll(text, "${", "$${")
		parts = append(parts, param.Name()+"="+text)
	}
	if p.jsonl {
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
	for i, part := range parts {
		parts[i] = shellQuote(part)
	}
	_, err := fmt.Fprintln(p.stderr, "quack "+strings.Join(parts, " "))
	return err
}

func shellQuote(text string) string {
	if text != "" && !strings.ContainsAny(text, " \t\r\n'\"$`\\;|&<>(){}[]*?!#~") {
		return text
	}
	return "'" + strings.ReplaceAll(text, "'", "'\"'\"'") + "'"
}

func (p presentation) runAction(ctx context.Context, app runner.Runner, request domain.Invocation, env map[string]string) int {
	prepared, err := app.Prepare(ctx, request, env)
	if err != nil {
		return p.fail("preparation", err, 1)
	}
	if err := p.invocation(prepared.Invocation()); err != nil {
		return p.fail("presentation", err, 1)
	}
	outcome, err := app.Run(ctx, prepared, func(log domain.Log) error {
		if p.jsonl {
			return writeJSON(p.stdout, struct {
				Type string `json:"type"`
				domain.Log
			}{
				"log",
				log,
			})
		}
		if _, err := fmt.Fprintln(p.stderr, log.Message); err != nil {
			return err
		}
		if log.Data != nil {
			_, err := fmt.Fprintln(p.stderr, string(log.Data))
			return err
		}
		return nil
	})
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
