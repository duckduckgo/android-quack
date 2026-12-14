package main

import (
	"fmt"
	"strings"
)

func commandHelp(name string) (string, bool) {
	if name == "" {
		return usage, true
	}
	var syntax string
	var description string
	options := " --timeout --output "
	switch name {
	case "ui":
		syntax = "ui [options]"
		description = "Open the terminal UI, ignoring AI_AGENT and CI. Terminal input and output are required.\n" +
			"--output json starts with structured data visible; /data toggles it."
		options += "--device --app --project "
	case "devices":
		syntax = "devices [options]"
		description = "List devices and discovered Quack-enabled apps."
	case "actions", "list":
		syntax = name + " [FILTER] [options]"
		description = "List " + name + "; FILTER matches a name or description without regard to case."
		options += "--device --app --project "
		if name == "list" {
			options += "--kind "
		}
	case "run":
		syntax = "run NAME [name=value ...] [options]"
		description = "Prepare and run an action or recipe. Pass title= for an explicit empty string and tags='[]' for an empty list.\n" +
			"Duplicate argument names fail. Recipes execute sequentially."
		options += "--device --app --project --kind --run-timeout "
	case "init":
		syntax = "init [options]"
		description = "Create configuration, a starter recipe, and editor types, preserving existing files.\n" +
			"Use --user for personal configuration; --user cannot be combined with --project."
		options += "--project --user "
	case "version":
		syntax = "version [options]"
		description = "Show the build version."
	case "help":
		return "Usage: quack help [COMMAND]\n\nShow general help, or help for COMMAND.\n", true
	default:
		return "", false
	}
	var text strings.Builder
	fmt.Fprintf(&text, "Usage: quack %s\n\n%s\n\nOptions:\n", syntax, description)
	for _, line := range strings.Split(usage, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && strings.Contains(options, " "+fields[0]+" ") {
			fmt.Fprintln(&text, line)
		} else if len(fields) > 0 && fields[0] == "--help," {
			fmt.Fprintln(&text, "  --help, -h               Show help for this command")
		}
	}
	if name == "init" {
		fmt.Fprintln(&text, "  --user                   Initialize personal configuration")
	}
	fmt.Fprintln(&text, "\nOptions may appear anywhere after the command. -- ends option parsing.")
	return text.String(), true
}
