package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/troubleshoot"
)

func argumentDiagnostic(p domain.ArgumentProblem) string {
	switch p.Category {
	case domain.MalformedArgumentCategory:
		return "expected an argument in name=value form"
	case domain.DuplicateArgumentCategory:
		return fmt.Sprintf("supply %q only once", p.Parameter)
	case domain.MissingValueCategory:
		return fmt.Sprintf("missing required argument %q", p.Parameter)
	case domain.UnknownArgumentCategory:
		return fmt.Sprintf("unknown argument %q", p.Parameter)
	case domain.InvalidExpansionCategory:
		return fmt.Sprintf("argument %q has an invalid variable reference; use ${NAME} or $${NAME} for a literal", p.Parameter)
	case domain.InvalidValueCategory:
		return fmt.Sprintf("invalid value for argument %q", p.Parameter)
	case domain.UnsetVariableCategory:
		return fmt.Sprintf("argument %q refers to unset variable %q", p.Parameter, p.Variable)
	default:
		return p.Error()
	}
}

func diagnostic(err error) string {
	var arguments *domain.ArgumentError
	if errors.As(err, &arguments) {
		lines := []string{
			fmt.Sprintf(
				"cannot prepare %s %q on %s %s",
				arguments.Capability.Kind(),
				arguments.Capability.Name(),
				arguments.Target.Serial,
				arguments.Target.Package,
			),
		}
		for _, p := range arguments.Problems {
			lines = append(lines, argumentDiagnostic(p))
		}
		return strings.Join(lines, "\n")
	}
	var lookup *domain.CatalogError
	if errors.As(err, &lookup) {
		switch lookup.Code {
		case domain.MissingCatalogCapability:
			kind := "action or recipe"
			if lookup.Kind != "" {
				kind = string(lookup.Kind)
			}
			return fmt.Sprintf("no %s named %q; use quack list to inspect available names", kind, lookup.Name)
		case domain.AmbiguousCatalogCapability:
			return fmt.Sprintf("capability %q is ambiguous; select --kind action or --kind recipe", lookup.Name)
		}
	}
	var problem *domain.TargetError
	if !errors.As(err, &problem) {
		return err.Error()
	}
	message := troubleshoot.Headline(problem)
	if advice := troubleshoot.Advice(problem); advice != "" {
		message += "; " + advice
	}
	if problem.Cause != nil {
		message += "\n  " + strings.ReplaceAll(problem.Cause.Error(), "\n", "\n  ")
	}
	if problem.SerialSource != "" && problem.SerialSource != domain.ExplicitDeviceSource {
		message += fmt.Sprintf("\n  device filter %q from %s", problem.Serial, problem.SerialSource)
	}
	for _, target := range problem.Candidates {
		message += fmt.Sprintf("\n  --device %q --app %q", target.Serial, target.Package)
	}
	for _, device := range problem.Devices {
		state := string(device.State)
		if device.Status != "" {
			state = device.Status
		}
		message += fmt.Sprintf("\n  device %q: %s", device.Serial, state)
		if len(device.Packages) != 0 {
			message += fmt.Sprintf("; apps %q", device.Packages)
		}
		if fix := troubleshoot.DeviceFix(device, problem.Package); fix != "" {
			message += "; " + fix
		}
	}
	return message
}
