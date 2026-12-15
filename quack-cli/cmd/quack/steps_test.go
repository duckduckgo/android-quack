package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type scriptedRecipe struct {
	events  []domain.Event
	outcome domain.Outcome
}

func (r scriptedRecipe) Start(ctx context.Context, environment runner.RecipeEnvironment) (runner.RecipeSession, error) {
	return r, nil
}

func (r scriptedRecipe) Execute(
	ctx context.Context,
	invocation domain.PreparedInvocation,
	call runner.ActionCall,
	onEvent func(event domain.Event) error,
) (domain.Outcome, *runner.ExecutionFailure) {
	for _, event := range r.events {
		if err := onEvent(event); err != nil {
			return domain.Outcome{}, &runner.ExecutionFailure{Cause: err, Request: domain.RequestNotSent}
		}
	}
	return r.outcome, nil
}

func (r scriptedRecipe) Close() error { return nil }

func failingRecipe() scriptedRecipe {
	return scriptedRecipe{
		events: []domain.Event{
			domain.StepStarted{Step: 1, Kind: domain.StepAction, Label: "app.login user=duck"},
			domain.Log{Message: "signing in\nstill signing in", Data: json.RawMessage(`{"attempt":1}`)},
			domain.StepFinished{Step: 1, Status: domain.StepOK, Duration: 1240 * time.Millisecond, Message: "signed in", Data: json.RawMessage(`{"user":"duck"}`)},
			domain.Log{Message: "between steps"},
			domain.StepStarted{Step: 2, Kind: domain.StepWait, Label: "2s"},
			domain.StepFinished{Step: 2, Status: domain.StepOK, Duration: 2 * time.Second},
			domain.StepStarted{Step: 3, Kind: domain.StepApp, Label: "open"},
			domain.StepFinished{Step: 3, Status: domain.StepFailed, Duration: 340 * time.Millisecond, Code: "open_app_failed", Message: "cannot open\n  app is missing"},
			domain.StepStarted{Step: 4, Kind: domain.StepShell, Label: "pm clear app"},
			domain.StepFinished{
				Step:     4,
				Status:   domain.StepFailed,
				Duration: 803 * time.Millisecond,
				Code:     "command_failed",
				Message:  "command exited with status 1",
				Command:  &domain.CommandResult{ExitCode: 1, Stdout: "", Stderr: "Error: denied\nhint: root\n"},
			},
			domain.StepStarted{Step: 5, Kind: domain.StepWait, Label: "1m00s"},
			domain.StepFinished{Step: 5, Status: domain.StepCanceled, Duration: 4200 * time.Millisecond},
		},
		outcome: domain.Outcome{
			Status:  domain.RunError,
			Request: domain.RequestAnswered,
			Code:    "command_failed",
			Message: "command exited with status 1",
			Step:    4,
		},
	}
}

func runScriptedRecipe(t *testing.T, program scriptedRecipe, p presentation) (int, string, string) {
	t.Helper()
	recipe := cliCapability(t, domain.RecipeKind, "setup", "", nil)
	local, err := domain.NewCatalog([]domain.Capability{recipe})
	require.NoError(t, err)
	app := runner.Runner{
		Catalog: &actionClient{catalog: actionCatalog(t)},
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{Catalog: local, Recipes: program}, nil
		},
	}
	var stdout, stderr bytes.Buffer
	p.stdout, p.stderr = &stdout, &stderr

	status := p.runAction(context.Background(), time.Minute, time.Minute, app, domain.Invocation{Name: "setup"}, nil)

	return status, stdout.String(), stderr.String()
}

func TestHumanRunShowsStepsOnStandardError(t *testing.T) {
	status, stdout, stderr := runScriptedRecipe(t, failingRecipe(), presentation{})

	assert.Equal(t, 1, status)
	assert.Equal(t, "failed\n", stdout)
	assert.Equal(t, `→ action: app.login user=duck
    signing in
    still signing in
    {"attempt":1}
✓ action: app.login user=duck · signed in · 1.2s
between steps
→ wait: 2s
✓ wait: 2s · 2s
→ app: open
✗ app: open · error[open_app_failed]: cannot open
      app is missing · 340ms
→ shell: pm clear app
✗ shell: pm clear app · exit 1 · 803ms
    Error: denied
    hint: root
→ wait: 1m00s
⊘ wait: 1m00s · canceled · 4.2s
✗ shell: pm clear app · exit 1 · 803ms
`, stderr)
}

func TestHumanRunIndentsMultiLineLabels(t *testing.T) {
	program := scriptedRecipe{
		events: []domain.Event{
			domain.StepStarted{Step: 1, Kind: domain.StepShell, Label: "echo a\necho b"},
			domain.StepFinished{Step: 1, Status: domain.StepOK, Duration: time.Second},
		},
		outcome: domain.Outcome{Status: domain.RunOK, Request: domain.RequestNotSent},
	}

	_, _, stderr := runScriptedRecipe(t, program, presentation{})

	assert.Equal(t, "→ shell: echo a\n    echo b\n✓ shell: echo a\n    echo b · 1s\n", stderr)
}

func TestJSONRunReportsStepEvents(t *testing.T) {
	status, stdout, stderr := runScriptedRecipe(t, failingRecipe(), presentation{jsonl: true, colorStdout: true, colorStderr: true})

	assert.Equal(t, 1, status)
	assert.Empty(t, stderr)
	assert.Equal(t, `{"type":"invocation","device":"phone","app":"com.example.debug","kind":"recipe","name":"setup","arguments":{}}
{"type":"step","state":"started","id":1,"kind":"action","label":"app.login user=duck"}
{"type":"log","message":"signing in\nstill signing in","data":{"attempt":1}}
{"type":"step","state":"finished","id":1,"status":"ok","duration_ms":1240,"message":"signed in","data":{"user":"duck"}}
{"type":"log","message":"between steps"}
{"type":"step","state":"started","id":2,"kind":"wait","label":"2s"}
{"type":"step","state":"finished","id":2,"status":"ok","duration_ms":2000}
{"type":"step","state":"started","id":3,"kind":"app","label":"open"}
{"type":"step","state":"finished","id":3,"status":"failed","duration_ms":340,"code":"open_app_failed","message":"cannot open\n  app is missing"}
{"type":"step","state":"started","id":4,"kind":"shell","label":"pm clear app"}
{"type":"step","state":"finished","id":4,"status":"failed","duration_ms":803,"code":"command_failed","message":"command exited with status 1","command":{"exitCode":1,"stdout":"","stderr":"Error: denied\nhint: root\n"}}
{"type":"step","state":"started","id":5,"kind":"wait","label":"1m00s"}
{"type":"step","state":"finished","id":5,"status":"canceled","duration_ms":4200}
{"type":"outcome","status":"error","request":"answered","code":"command_failed","message":"command exited with status 1","step":4}
`, stdout)
}

func TestHumanRunColorsStepsOnATerminal(t *testing.T) {
	_, stdout, stderr := runScriptedRecipe(t, failingRecipe(), presentation{colorStderr: true})

	assert.Equal(t, "failed\n", stdout)
	assert.Equal(t, "→ action: app.login user=duck\n"+
		"    signing in\n"+
		"    still signing in\n"+
		"    {\"attempt\":1}\n"+
		"\x1b[32m✓ action: app.login user=duck · signed in · 1.2s\x1b[0m\n"+
		"between steps\n"+
		"→ wait: 2s\n"+
		"\x1b[32m✓ wait: 2s · 2s\x1b[0m\n"+
		"→ app: open\n"+
		"\x1b[33m✗ app: open · error[open_app_failed]: cannot open\x1b[0m\n"+
		"\x1b[33m      app is missing · 340ms\x1b[0m\n"+
		"→ shell: pm clear app\n"+
		"\x1b[33m✗ shell: pm clear app · exit 1 · 803ms\x1b[0m\n"+
		"    Error: denied\n"+
		"    hint: root\n"+
		"→ wait: 1m00s\n"+
		"\x1b[33m⊘ wait: 1m00s · canceled · 4.2s\x1b[0m\n"+
		"\x1b[31m✗ shell: pm clear app · exit 1 · 803ms\x1b[0m\n", stderr)
}

func TestHumanRunWithoutColorRepeatsTheFailedStep(t *testing.T) {
	_, stdout, stderr := runScriptedRecipe(t, failingRecipe(), presentation{})

	assert.NotContains(t, stdout+stderr, "\x1b[")
	assert.True(t, strings.HasSuffix(stderr, "⊘ wait: 1m00s · canceled · 4.2s\n✗ shell: pm clear app · exit 1 · 803ms\n"))
}

func TestHumanRunPrintsTheOutcomeLineFirst(t *testing.T) {
	data := json.RawMessage(`{"user":"duck"}`)
	failedStep := []domain.Event{
		domain.StepStarted{Step: 1, Kind: domain.StepApp, Label: "open"},
		domain.StepFinished{Step: 1, Status: domain.StepFailed, Duration: time.Second, Code: "open_app_failed", Message: "cannot open"},
	}
	tests := []struct {
		name    string
		program scriptedRecipe
		stdout  string
	}{
		{
			name:    "success without message keeps data",
			program: scriptedRecipe{outcome: domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered, Data: data}},
			stdout:  "done\n{\"user\":\"duck\"}\n",
		},
		{
			name:    "rejection keeps data without a code line",
			program: scriptedRecipe{outcome: domain.Outcome{Status: domain.RunError, Request: domain.RequestAnswered, Code: "denied", Message: "no account", Data: data}},
			stdout:  "error[denied]: no account\n{\"user\":\"duck\"}\n",
		},
		{
			name: "escaped step failure keeps data",
			program: scriptedRecipe{events: failedStep, outcome: domain.Outcome{
				Status: domain.RunError, Request: domain.RequestAnswered, Code: "open_app_failed", Message: "cannot open", Data: data, Step: 1,
			}},
			stdout: "failed\n{\"user\":\"duck\"}\n",
		},
		{
			name: "rethrown failure keeps data",
			program: scriptedRecipe{events: failedStep, outcome: domain.Outcome{
				Status: domain.RunError, Request: domain.RequestAnswered, Code: "open_app_failed", Message: "run setup first", Data: data, Step: 1,
			}},
			stdout: "error[open_app_failed]: run setup first\n{\"user\":\"duck\"}\n",
		},
		{
			name:    "disconnect after sending",
			program: scriptedRecipe{outcome: domain.Outcome{Status: domain.RunDisconnected, Request: domain.RequestUnanswered, Message: "connection reset by peer"}},
			stdout:  "disconnected: connection reset by peer · the app may have run the action\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, stdout, _ := runScriptedRecipe(t, test.program, presentation{})

			assert.Equal(t, test.stdout, stdout)
		})
	}
}

func TestHumanRunColorsTheOutcomeOnATerminal(t *testing.T) {
	tests := []struct {
		outcome domain.Outcome
		stdout  string
	}{
		{
			outcome: domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered, Message: "signed in", Data: json.RawMessage(`{"user":"duck"}`)},
			stdout:  "\x1b[32msigned in\x1b[0m\n{\"user\":\"duck\"}\n",
		},
		{
			outcome: domain.Outcome{Status: domain.RunCanceled, Request: domain.RequestNotSent, Message: "context canceled"},
			stdout:  "\x1b[33mcanceled: context canceled\x1b[0m\n",
		},
		{
			outcome: domain.Outcome{Status: domain.RunError, Request: domain.RequestAnswered, Code: "boom", Message: "it broke"},
			stdout:  "\x1b[31merror[boom]: it broke\x1b[0m\n",
		},
	}
	for _, test := range tests {
		t.Run(string(test.outcome.Status), func(t *testing.T) {
			_, stdout, stderr := runScriptedRecipe(t, scriptedRecipe{outcome: test.outcome}, presentation{colorStdout: true})

			assert.Equal(t, test.stdout, stdout)
			assert.Empty(t, stderr)
		})
	}
}
