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

// scriptedRecipe is a recipe program that emits fixed events and returns a fixed
// outcome, standing in for the recipe runtime.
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
			return domain.Outcome{}, &runner.ExecutionFailure{Cause: err, Remote: domain.RemoteNotSent}
		}
	}
	return r.outcome, nil
}

func (r scriptedRecipe) Close() error { return nil }

func runScriptedRecipe(t *testing.T, jsonl bool, color bool) (int, string, string) {
	t.Helper()
	recipe := cliCapability(t, domain.RecipeKind, "setup", "", nil)
	local, err := domain.NewCatalog([]domain.Capability{recipe})
	require.NoError(t, err)
	program := scriptedRecipe{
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
			Remote:  domain.RemoteReplied,
			Code:    "command_failed",
			Message: "command exited with status 1",
			Step:    4,
		},
	}
	app := runner.Runner{
		Catalog: &actionClient{catalog: actionCatalog(t)},
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{Catalog: local, Recipes: program}, nil
		},
	}
	var stdout, stderr bytes.Buffer
	p := presentation{stdout: &stdout, stderr: &stderr, jsonl: jsonl, color: color}

	status := p.runAction(context.Background(), app, domain.Invocation{Name: "setup"}, nil)

	return status, stdout.String(), stderr.String()
}

func TestHumanRunShowsStepsOnStandardError(t *testing.T) {
	status, stdout, stderr := runScriptedRecipe(t, false, false)

	assert.Equal(t, 1, status)
	assert.Equal(t, "error [replied]: command exited with status 1\ncode: command_failed\n", stdout)
	assert.Equal(t, `→ action: app.login user=duck
    signing in
    still signing in
    {"attempt":1}
✓ action: app.login user=duck · signed in · 1.2s
between steps
→ wait: 2s
✓ wait: 2s · 2s
→ app: open
✗ app: open · open_app_failed: cannot open
      app is missing · 340ms
→ shell: pm clear app
✗ shell: pm clear app · exit 1 · 803ms
    Error: denied
    hint: root
→ wait: 1m00s
⊘ wait: 1m00s · canceled · 4.2s
`, stderr)
}

func TestJSONRunReportsStepEvents(t *testing.T) {
	status, stdout, stderr := runScriptedRecipe(t, true, true)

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
{"type":"outcome","status":"error","remote":"replied","code":"command_failed","message":"command exited with status 1","step":4}
`, stdout)
}

func TestHumanRunColorsFailedStepsOnATerminal(t *testing.T) {
	_, stdout, stderr := runScriptedRecipe(t, false, true)

	assert.NotContains(t, stdout, "\x1b[")
	assert.Contains(t, stderr, "\x1b[31m✗ app: open · open_app_failed: cannot open\x1b[0m\n\x1b[31m      app is missing · 340ms\x1b[0m\n")
	assert.Contains(t, stderr, "\x1b[31m✗ shell: pm clear app · exit 1 · 803ms\x1b[0m\n    Error: denied\n    hint: root\n")
	assert.Equal(t, 3, strings.Count(stderr, "\x1b[31m"), "only failed step lines are red")
	assert.Contains(t, stderr, "✓ action: app.login user=duck · signed in · 1.2s\n")
}
