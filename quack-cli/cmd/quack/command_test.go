package main

import (
	"testing"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommandOptionsMayAppearBetweenArguments(t *testing.T) {
	cases := [][]string{
		{"run", "--app", "com.example.debug", "--output", "json", "--device", "phone", "--kind", "action", "inspect", "title=", "tags=[]"},
		{"run", "inspect", "--app", "com.example.debug", "title=", "--output=json", "--device", "phone", "tags=[]", "--kind", "action"},
	}
	want := command{name: "run", pkg: "com.example.debug", output: "json", serial: "phone", kind: domain.ActionKind,
		timeout: 10 * time.Second, runTimeout: 5 * time.Minute, args: []string{"inspect", "title=", "tags=[]"}}
	for _, args := range cases {
		got, err := parseCommand(args)

		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
}

func TestBareCommandRequestsAutomaticStartup(t *testing.T) {
	got, err := parseCommand(nil)

	require.NoError(t, err)
	assert.Equal(t, command{startup: true, help: true, timeout: 10 * time.Second, runTimeout: 5 * time.Minute, output: "human"}, got)
}

func TestZeroTimeoutsMeanNoLimit(t *testing.T) {
	got, err := parseCommand([]string{"run", "inspect", "--timeout", "0", "--run-timeout=0"})

	require.NoError(t, err)
	assert.Zero(t, got.timeout)
	assert.Zero(t, got.runTimeout)
}

func TestRunTimeoutAcceptsADuration(t *testing.T) {
	got, err := parseCommand([]string{"run", "inspect", "--run-timeout", "90s"})

	require.NoError(t, err)
	assert.Equal(t, 90*time.Second, got.runTimeout)
	assert.Equal(t, 10*time.Second, got.timeout)
}

func TestOptionTerminatorAndAssignmentValuesRemainLiteral(t *testing.T) {
	args := []string{"run", "inspect", "title=--help", "--", "--output", "json", "--help"}

	got, err := parseCommand(args)

	require.NoError(t, err)
	assert.Equal(t, []string{"inspect", "title=--help", "--output", "json", "--help"}, got.args)
	assert.Equal(t, "human", got.output)
	assert.False(t, got.help)
}

func TestHelpFormsSelectTheSameCommand(t *testing.T) {
	cases := [][]string{{"help", "run"}, {"run", "--help"}, {"run", "-h"}}
	for _, args := range cases {
		got, err := parseCommand(args)

		require.NoError(t, err)
		assert.Equal(t, "run", got.name)
		assert.True(t, got.help)
		assert.False(t, got.startup)
	}
}

func TestExplicitHelpDoesNotRequestInteractiveStartup(t *testing.T) {
	args := []string{"--help"}

	got, err := parseCommand(args)

	require.NoError(t, err)
	assert.True(t, got.help)
	assert.False(t, got.startup)
}

func TestCommandRejectsConflictingAndInapplicableFlags(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			"ui positional argument",
			[]string{"ui", "inspect"},
			"expected no positional arguments",
		},
		{
			"unknown command",
			[]string{"unknown"},
			"unknown command; use quack --help",
		},
		{
			"invalid implicit output",
			[]string{
				"--output",
				"unknown",
			},
			"put options after a command; use quack ui for TUI options",
		},
		{
			"invalid implicit kind",
			[]string{
				"--kind",
				"unknown",
			},
			"put options after a command; use quack ui for TUI options",
		},
		{
			"implicit user",
			[]string{
				"--user",
			},
			"put options after a command; use quack ui for TUI options",
		},
		{
			"version app",
			[]string{
				"version",
				"--app",
				"com.example",
			},
			"--app does not apply to version",
		},
		{
			"version false",
			[]string{
				"--version=false",
			},
			"put options after a command; use quack ui for TUI options",
		},
		{
			"conflicting device",
			[]string{
				"run",
				"--device",
				"one",
				"--device",
				"two",
				"inspect",
			},
			"conflicting repeated --device values",
		},
		{
			"invalid kind",
			[]string{
				"run",
				"--kind",
				"unknown",
				"inspect",
			},
			"--kind must be action or recipe",
		},
		{
			"kind without value",
			[]string{
				"run",
				"--kind=",
				"inspect",
			},
			"--kind must be nonempty",
		},
		{
			"removed open command",
			[]string{
				"open",
			},
			"unknown command; use quack --help",
		},
		{
			"removed open help",
			[]string{
				"help",
				"open",
			},
			"unknown command; use quack --help",
		},
		{
			"removed json flag",
			[]string{
				"--json",
				"version",
			},
			"put options after a command; use quack ui for TUI options",
		},
		{
			"removed jsonl value",
			[]string{
				"version",
				"--output",
				"jsonl",
			},
			"--output must be human or json",
		},
		{
			"invalid output",
			[]string{
				"devices",
				"--output",
				"unknown",
			},
			"--output must be human or json",
		},
		{
			"output conflict",
			[]string{
				"devices",
				"--output",
				"json",
				"--output",
				"human",
			},
			"conflicting repeated --output values",
		},
		{
			"user run",
			[]string{
				"run",
				"--user",
				"inspect",
			},
			"--user applies to init",
		},
		{
			"user root",
			[]string{
				"init",
				"--user",
				"--project",
				".",
			},
			"init --user cannot select --project",
		},
		{
			"devices app",
			[]string{
				"devices",
				"--app",
				"com.example",
			},
			"--app does not apply to devices",
		},
		{
			"negative timeout",
			[]string{
				"run",
				"--timeout=-1s",
				"inspect",
			},
			"--timeout must be a duration of 0 or more",
		},
		{
			"negative run timeout",
			[]string{
				"run",
				"--run-timeout=-1s",
				"inspect",
			},
			"--run-timeout must be a duration of 0 or more",
		},
		{
			"list run timeout",
			[]string{
				"list",
				"--run-timeout",
				"1m",
			},
			"--run-timeout applies to run",
		},
		{
			"ui run timeout",
			[]string{
				"ui",
				"--run-timeout",
				"1m",
			},
			"--run-timeout applies to run",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseCommand(tc.args)

			require.EqualError(t, err, tc.want)
		})
	}
}

func TestUICommandRetainsTargetAndOutputOptions(t *testing.T) {
	args := []string{"ui", "--device", "phone", "--app", "com.example.debug", "--project", "/project", "--output", "json"}
	want := command{name: "ui", serial: "phone", pkg: "com.example.debug", project: "/project", output: "json", timeout: 10 * time.Second,
		runTimeout: 5 * time.Minute, args: []string{}}

	got, err := parseCommand(args)

	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestCommandRejectsMisplacedAndIncompleteOptions(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"root output", []string{"--output", "json", "ui"}, "put options after a command; use quack ui for TUI options"},
		{"root help with options", []string{"--help", "--output", "json"}, "put options after a command; use quack ui for TUI options"},
		{"unknown trailing option", []string{"run", "inspect", "--unknown"}, "invalid command options; use quack --help"},
		{"missing trailing value", []string{"run", "inspect", "--output"}, "--output requires a value"},
		{"too many help commands", []string{"help", "run", "ui"}, "help accepts at most one command"},
		{"unknown help command", []string{"help", "missing"}, "unknown command; use quack --help"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseCommand(tc.args)

			require.EqualError(t, err, tc.want)
		})
	}
}

func TestOptionValuesAreNotParsedAsOptions(t *testing.T) {
	args := []string{"run", "inspect", "--app", "--help", "--output=json", "title="}

	got, err := parseCommand(args)

	require.NoError(t, err)
	assert.Equal(t, "--help", got.pkg)
	assert.False(t, got.help)
	assert.Equal(t, "json", got.output)
	assert.Equal(t, []string{"inspect", "title="}, got.args)
}

func TestRunHelpDescribesOnlyApplicableOptions(t *testing.T) {
	want := `Usage: quack run NAME [name=value ...] [options]

Prepare and run an action or recipe. Pass title= for an explicit empty string and tags='[]' for an empty list.
Duplicate argument names fail. Recipes execute sequentially.

Options:
  --device SERIAL          Select an exact device; overrides ANDROID_SERIAL
  --app PACKAGE            Select an exact app
  --project ROOT           Select a project root containing .quack/config.toml
  --kind action|recipe     Select a capability kind for list or run
  --timeout DURATION       Bound discovery and preparation; default 10s, 0 for no limit
  --run-timeout DURATION   Bound how long a run lasts; default 5m, 0 for no limit
  --output human|json      Human output by default; one JSON record per stdout line
  --help, -h               Show help for this command

Options may appear anywhere after the command. -- ends option parsing.
`

	got, ok := commandHelp("run")

	require.True(t, ok)
	assert.Equal(t, want, got)
}
