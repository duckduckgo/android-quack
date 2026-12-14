// Command quack runs capabilities and starts the interactive terminal UI.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/duckduckgo/android-quack/quack-cli/internal/bootstrap"
	"github.com/duckduckgo/android-quack/quack-cli/internal/config"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/recipe"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/duckduckgo/android-quack/quack-cli/internal/tui"
	"golang.org/x/term"
)

// Version is set by release builds with -ldflags '-X main.Version=VERSION'.
var Version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	status := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(status)
}

func run(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) int {
	c, err := parseCommand(args)
	p := presentation{
		stdout:      stdout,
		stderr:      stderr,
		jsonl:       c.output == "json",
		colorStdout: terminal(stdout) && os.Getenv("NO_COLOR") == "",
		colorStderr: terminal(stderr) && os.Getenv("NO_COLOR") == "",
	}
	if err != nil {
		return p.fail("usage", err, 2)
	}
	hasTerminal := terminal(stdout) && term.IsTerminal(int(os.Stdin.Fd()))
	interactive := !c.help && c.name == "ui" || c.startup && opensTUI(hasTerminal, os.Getenv)
	if c.help && !interactive {
		help, _ := commandHelp(c.name)
		return p.text("help", help)
	}
	switch c.name {
	case "version":
		return p.text("version", "quack "+Version+"\n")
	case "init":
		location, err := bootstrap.Location(c.project)
		if err != nil {
			return p.fail("configuration", err, 1)
		}
		result, err := config.Initialize(location, c.user, recipe.Starter(c.user), recipe.EditorTypes())
		if err != nil {
			return p.fail("configuration", err, 1)
		}
		files := make([]initializationFileOutput, 0, len(result.Files))
		for _, file := range result.Files {
			files = append(files, initializationFileOutput{
				file.Path,
				file.Created,
				file.Updated,
			})
		}
		if p.jsonl {
			err = writeJSON(stdout, struct {
				Type  string                     `json:"type"`
				Files []initializationFileOutput `json:"files"`
			}{
				"initialization",
				files,
			})
		} else {
			for _, file := range result.Files {
				verb := "Preserved"
				if file.Created {
					verb = "Created"
				} else if file.Updated {
					verb = "Updated"
				}
				if _, err = fmt.Fprintf(stdout, "%s %s\n", verb, file.Path); err != nil {
					break
				}
			}
		}
		if err != nil {
			return p.fail("presentation", err, 1)
		}
		return 0
	}
	if c.name == "ui" && !hasTerminal {
		return p.fail("usage", fmt.Errorf("ui requires terminal input and output"), 2)
	}
	var inputs map[string]domain.Input
	if c.name == "run" {
		var problems []domain.ArgumentProblem
		inputs, problems = domain.ParseTextArguments(c.args[1:])
		if len(problems) != 0 {
			return p.failArguments(problems, 2)
		}
	}
	execution := ctx
	if !interactive {
		var cancel context.CancelFunc
		ctx, cancel = runner.WithLimit(ctx, c.timeout)
		defer cancel()
	}
	env := bootstrap.Environment()
	var onWarning func(warning error) error
	if !interactive {
		onWarning = func(warning error) error { return p.diagnostic("warning", "configuration", warning) }
	}
	app := bootstrap.New(c.project, env, onWarning)
	if interactive {
		err := tui.Run(ctx, app, tui.Options{
			Version:     Version,
			ShowData:    c.output == "json",
			Input:       os.Stdin,
			Output:      stdout,
			Environment: env,
			Serial:      c.serial,
			Package:     c.pkg,
			Timeout:     c.timeout,
			UI: func(target domain.Target) (tui.Preferences, error) {
				location, err := bootstrap.Location(c.project)
				if err != nil {
					return tui.Preferences{}, err
				}
				settings, err := config.Load(location)
				if err != nil {
					return tui.Preferences{}, err
				}
				selected, err := settings.Resolve(target.Package)
				preferences := tui.Preferences{ShowData: selected.ShowData, GroupNamespaces: selected.GroupNamespaces}
				for _, warning := range selected.Warnings {
					preferences.Warnings = append(preferences.Warnings, warning.Error())
				}
				return preferences, err
			},
		})
		if ctx.Err() != nil {
			return 130
		}
		if err != nil {
			return p.fail("terminal", err, 1)
		}
		return 0
	}
	if c.name == "run" {
		request := domain.Invocation{
			Serial:  c.serial,
			Package: c.pkg,
			Name:    c.args[0],
			Kind:    c.kind,
			Inputs:  inputs,
		}
		return p.runAction(execution, c.timeout, c.runTimeout, app, request, env)
	}
	if c.name == "devices" {
		devices, err := app.Catalog.Discover(ctx)
		if err != nil {
			return p.fail("discovery", err, 1)
		}
		if err := p.devices(devices); err != nil {
			return p.fail("presentation", err, 1)
		}
		return 0
	}
	target, err := app.Select(ctx, c.serial, c.pkg)
	if err != nil {
		return p.fail("target", err, 1)
	}
	kind := c.kind
	if c.name == "actions" {
		kind = domain.ActionKind
	}
	var description runner.Description
	if kind == domain.ActionKind {
		description, err = app.DescribeActions(ctx, target)
	} else {
		description, err = app.Describe(ctx, target)
	}
	if err != nil {
		return p.fail("catalog", err, 1)
	}
	filter := ""
	if len(c.args) != 0 {
		filter = c.args[0]
	}
	if err := p.catalog(target, description.Catalog, kind, filter); err != nil {
		return p.fail("presentation", err, 1)
	}
	return 0
}

func opensTUI(terminal bool, getenv func(name string) string) bool {
	ci := getenv("CI")
	return terminal && getenv("AI_AGENT") == "" && (ci == "" || ci == "false" || ci == "0")
}

func terminal(w io.Writer) bool {
	file, ok := w.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(file.Fd()))
}
