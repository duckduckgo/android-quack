package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
)

const usage = `Usage: quack COMMAND [options] [arguments]

Commands:
  ui                       Open the terminal UI explicitly
  devices                  List devices and discovered apps
  actions [FILTER]         List action definitions; FILTER matches name or description
  list [FILTER]            List capabilities, optionally selected by --kind
  run NAME [name=value ...] Prepare and run an action or recipe
  init [--user]            Create starter, editor types, and configuration
  version                  Show the build version
  help [COMMAND]           Show general or command help

Options may appear anywhere after COMMAND, before --:
  --device SERIAL          Select an exact device; overrides ANDROID_SERIAL
  --app PACKAGE            Select an exact app
  --project ROOT           Select a project root containing .quack/config.toml
  --kind action|recipe     Select a capability kind for list or run
  --timeout DURATION       Bound discovery and preparation; default 10s, 0 for no limit
  --run-timeout DURATION   Bound how long a run lasts; default 5m, 0 for no limit
  --output human|json      Human output by default; one JSON record per stdout line
  --help, -h               Show help: quack --help or quack COMMAND --help

Pass title= for an explicit empty string, tags='[]' for an empty string list,
and tags='["eu","us"]' for two elements. The shell removes the single quotes.
Duplicate argument names fail.
init creates .quack/config.toml in the current directory or --project ROOT.
init --user creates $XDG_CONFIG_HOME/quack/config.toml or ~/.config/quack/config.toml.
Initialization keeps existing recipes and recipe entries and refreshes quack.d.ts.
Use list --kind recipe to inspect configured recipes. Recipes execute sequentially.
Without a command, terminals open the target picker and capability browser.
With --output json, the TUI starts with structured data visible; /data toggles it.
Startup shows help outside a terminal or when AI_AGENT is nonempty.
CI also suppresses the TUI unless its value is empty, false, or 0.
quack ui requires terminal input and output and ignores AI_AGENT and CI.
Use quack help COMMAND or quack COMMAND --help for command help.
`

type command struct {
	startup    bool
	help       bool
	name       string
	serial     string
	pkg        string
	project    string
	kind       domain.CapabilityKind
	timeout    time.Duration
	runTimeout time.Duration
	output     string
	user       bool
	args       []string
}

func parseCommand(args []string) (command, error) {
	c := command{
		timeout:    10 * time.Second,
		runTimeout: 5 * time.Minute,
		output:     "human",
	}
	if len(args) == 0 {
		c.startup, c.help = true, true
		return c, nil
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		c.help = true
		return c, nil
	}
	if strings.HasPrefix(args[0], "-") {
		return c, errors.New("put options after a command; use quack ui for TUI options")
	}
	c.name = args[0]
	if c.name == "help" {
		if len(args) > 2 {
			return c, errors.New("help accepts at most one command")
		}
		c.name, c.help = "", true
		if len(args) == 2 {
			c.name = args[1]
			if c.name == "--help" || c.name == "-h" {
				c.name = "help"
			}
		}
		if _, ok := commandHelp(c.name); !ok {
			return c, errors.New("unknown command; use quack --help")
		}
		return c, nil
	}
	seen := map[string]string{}
	var optionError error
	flags := flag.NewFlagSet("quack", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Usage = func() {}
	for _, name := range []string{
		"device",
		"app",
		"project",
		"kind",
		"timeout",
		"run-timeout",
		"output",
	} {
		flags.Func(name, "", func(value string) (err error) {
			defer func() {
				if err != nil {
					optionError = err
				}
			}()
			if previous, ok := seen[name]; ok && previous != value {
				return fmt.Errorf("conflicting repeated --%s values", name)
			}
			seen[name] = value
			if value == "" {
				return fmt.Errorf("--%s must be nonempty", name)
			}
			switch name {
			case "device":
				c.serial = value
			case "app":
				c.pkg = value
			case "project":
				c.project = value
			case "kind":
				c.kind = domain.CapabilityKind(value)
			case "output":
				c.output = value
			case "timeout", "run-timeout":
				duration, err := time.ParseDuration(value)
				if err != nil || duration < 0 {
					return fmt.Errorf("--%s must be a duration of 0 or more", name)
				}
				if name == "timeout" {
					c.timeout = duration
				} else {
					c.runTimeout = duration
				}
			}
			return nil
		})
	}
	flags.BoolVar(&c.user, "user", c.user, "")
	flags.BoolVar(&c.help, "help", false, "")
	flags.BoolVar(&c.help, "h", false, "")
	options, positional, splitErr := splitCommandOptions(flags, args[1:])
	if err := flags.Parse(options); err != nil {
		if optionError != nil {
			return c, optionError
		}
		return c, errors.New("invalid command options; use quack --help")
	}
	if splitErr != nil {
		return c, splitErr
	}
	c.args = positional
	if _, ok := commandHelp(c.name); !ok {
		return c, errors.New("unknown command; use quack --help")
	}

	if c.output != "human" && c.output != "json" {
		return c, errors.New("--output must be human or json")
	}
	if c.kind != "" && c.kind != domain.ActionKind && c.kind != domain.RecipeKind {
		return c, errors.New("--kind must be action or recipe")
	}
	if _, ok := seen["kind"]; ok && c.name != "run" && c.name != "list" {
		return c, errors.New("--kind applies to list and run")
	}
	if _, ok := seen["run-timeout"]; ok && c.name != "run" {
		return c, errors.New("--run-timeout applies to run")
	}
	if c.user && c.name != "init" {
		return c, errors.New("--user applies to init")
	}
	if c.name == "init" && c.user && c.project != "" {
		return c, errors.New("init --user cannot select --project")
	}
	for _, option := range []string{
		"device",
		"app",
		"project",
	} {
		if _, ok := seen[option]; ok &&
			(c.name == "version" || c.name == "devices" || c.name == "init" && option != "project") {
			return c, fmt.Errorf("--%s does not apply to %s", option, c.name)
		}
	}
	if c.help {
		return c, nil
	}
	switch c.name {
	case "run":
		if len(c.args) == 0 {
			return c, errors.New("run requires an action name")
		}
	case "actions", "list":
		if len(c.args) > 1 {
			return c, errors.New("expected at most one filter")
		}
	default:
		if len(c.args) != 0 {
			return c, errors.New("expected no positional arguments")
		}
	}
	return c, nil
}

// splitCommandOptions preserves option values and positional order while allowing
// options between arguments. Tokens after -- remain positional even with a leading hyphen.
func splitCommandOptions(flags *flag.FlagSet, args []string) ([]string, []string, error) {
	options := []string{}
	positional := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			continue
		}
		name, _, hasValue := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
		option := flags.Lookup(name)
		if option == nil {
			return options, positional, errors.New("invalid command options; use quack --help")
		}
		options = append(options, arg)
		boolean, ok := option.Value.(interface{ IsBoolFlag() bool })
		if hasValue || ok && boolean.IsBoolFlag() {
			continue
		}
		if i+1 == len(args) {
			return options[:len(options)-1], positional, fmt.Errorf("--%s requires a value", name)
		}
		i++
		options = append(options, args[i])
	}
	return options, positional, nil
}
