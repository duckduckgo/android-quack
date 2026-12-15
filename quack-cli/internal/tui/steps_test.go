package tui

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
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

func runRecipe(t *testing.T, showData bool, outcome domain.Outcome, events ...domain.Event) (*model, func()) {
	t.Helper()
	recipe := capability(t, domain.RecipeKind)
	local, err := domain.NewCatalog([]domain.Capability{recipe})
	require.NoError(t, err)
	m := browser(t, recipe, nil)
	m.preferences.ShowData = showData
	m.app.Catalog = catalogClient{devices: []domain.Device{
		{Serial: "device-1", State: domain.DeviceReady, Packages: []string{"com.example.debug"}},
	}}
	m.app.LocalCatalog = func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
		return runner.LocalCapabilities{Catalog: local, Recipes: scriptedRecipe{events: events, outcome: outcome}}, nil
	}
	prepare := m.prepare()
	m.Update(prepare())
	require.True(t, m.prepared.Valid())
	batch := m.startActivity()().(tea.BatchMsg)
	go batch[0]()
	next := batch[1]
	return m, func() {
		t.Helper()
		require.NotNil(t, next, "the run already ended")
		_, next = m.Update(next())
	}
}

func runAll(t *testing.T, showData bool, outcome domain.Outcome, events ...domain.Event) *model {
	t.Helper()
	m, step := runRecipe(t, showData, outcome, events...)
	for range len(events) + 1 {
		step()
	}
	require.False(t, m.running())
	return m
}

func runRows(m *model) []string {
	var rows []string
	for _, row := range m.log.view() {
		rows = append(rows, strings.TrimRight(row, " "))
	}
	for i, row := range rows {
		if strings.HasPrefix(ansi.Strip(row), "› ") {
			rows = rows[i+1:]
			break
		}
	}
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	return rows
}

func runText(m *model) []string {
	rows := runRows(m)
	for i, row := range rows {
		rows[i] = ansi.Strip(row)
	}
	return rows
}

func rowWith(t *testing.T, m *model, prefix string) string {
	t.Helper()
	for _, row := range runRows(m) {
		if strings.HasPrefix(ansi.Strip(row), prefix) {
			return row
		}
	}
	t.Fatalf("no row starts with %q in %q", prefix, runText(m))
	return ""
}

const (
	red    = "\x1b[31m"
	green  = "\x1b[32m"
	yellow = "\x1b[33m"
)

var runDuration = regexp.MustCompile(`^(done|failed) · \d+ms$`)

func TestRecipeStepIsOneLineUpdatedInPlace(t *testing.T) {
	m, step := runRecipe(t, false, domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered},
		domain.Log{Message: "preparing"},
		domain.StepStarted{Step: 1, Kind: domain.StepAction, Label: "app.login user=duck"},
		domain.Log{Message: "signing in\nstill signing in"},
		domain.StepFinished{Step: 1, Status: domain.StepOK, Duration: 1240 * time.Millisecond, Message: "signed in"},
		domain.Log{Message: "between steps"},
	)

	step()
	step()
	assert.Equal(t, []string{"preparing", "⣾ action: app.login user=duck"}, runText(m))
	assert.NotContains(t, rowWith(t, m, "⣾ action"), "\x1b[3")

	m.Update(m.spinner.Tick())
	step()
	assert.Equal(t, []string{
		"preparing",
		"⣽ action: app.login user=duck",
		"    signing in",
		"    still signing in",
	}, runText(m))

	step()
	step()
	step()
	rows := runText(m)
	require.Len(t, rows, 6)
	assert.Equal(t, []string{
		"preparing",
		"✓ action: app.login user=duck · signed in · 1.2s",
		"    signing in",
		"    still signing in",
		"between steps",
	}, rows[:5])
	assert.Regexp(t, runDuration, rows[5])
	assert.True(t, strings.HasPrefix(rows[5], "done"))
	assert.Contains(t, rowWith(t, m, "✓ action"), green)
	assert.NotContains(t, rowWith(t, m, "    signing in"), "\x1b[3")
	assert.NotContains(t, rowWith(t, m, "between steps"), "\x1b[3")
	assert.Contains(t, rowWith(t, m, "done"), green)
}

func TestSelectionOnTheSpinnerLineSurvivesATick(t *testing.T) {
	m, step := runRecipe(t, false, domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered},
		domain.Log{Message: "preparing"},
		domain.StepStarted{Step: 1, Kind: domain.StepAction, Label: "app.login user=duck"},
	)
	step()
	step()
	spinner := slices.IndexFunc(m.log.rows, func(row logRow) bool { return strings.HasPrefix(ansi.Strip(row.text), "⣾ action") })
	require.Positive(t, spinner)
	m.log.marked = &span{from: point{row: spinner - 1, col: 0}, to: point{row: spinner, col: 23}}
	m.log.mouse = mouse{dragging: true, anchor: point{row: spinner, col: 2}, pressed: point{row: spinner, col: 2}, pressedAt: time.Now()}

	m.Update(m.spinner.Tick())

	require.NotNil(t, m.log.marked)
	assert.Equal(t, "preparing\n⣽ action: app.login user", m.log.markedText())
	assert.True(t, m.log.mouse.dragging)
	assert.False(t, m.log.mouse.pressedAt.IsZero())
}

func TestCaughtStepFailureStaysAWarning(t *testing.T) {
	m := runAll(t, false, domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered},
		domain.StepStarted{Step: 1, Kind: domain.StepApp, Label: "open"},
		domain.StepFinished{Step: 1, Status: domain.StepFailed, Duration: 340 * time.Millisecond, Code: "open_app_failed", Message: "cannot open"},
	)

	rows := runText(m)
	require.Len(t, rows, 2)
	assert.Equal(t, "✗ app: open · error[open_app_failed]: cannot open · 340ms", rows[0])
	assert.Contains(t, rowWith(t, m, "✗ app: open"), yellow)
	assert.Regexp(t, runDuration, rows[1])
	assert.True(t, strings.HasPrefix(rows[1], "done"))
}

func TestEscapedStepFailureTurnsRedAndNamesNoReasonTwice(t *testing.T) {
	m := runAll(t, false, domain.Outcome{
		Status:  domain.RunError,
		Request: domain.RequestAnswered,
		Code:    "open_app_failed",
		Message: "cannot open",
		Step:    2,
	},
		domain.StepStarted{Step: 1, Kind: domain.StepApp, Label: "open"},
		domain.StepFinished{Step: 1, Status: domain.StepFailed, Duration: 340 * time.Millisecond, Code: "open_app_failed", Message: "first try"},
		domain.StepStarted{Step: 2, Kind: domain.StepApp, Label: "open"},
		domain.StepFinished{Step: 2, Status: domain.StepFailed, Duration: 1500 * time.Millisecond, Code: "open_app_failed", Message: "cannot open"},
	)

	rows := runText(m)
	require.Len(t, rows, 3)
	assert.Equal(t, "✗ app: open · error[open_app_failed]: first try · 340ms", rows[0])
	assert.Equal(t, "✗ app: open · error[open_app_failed]: cannot open · 1.5s", rows[1])
	assert.Regexp(t, runDuration, rows[2])
	assert.True(t, strings.HasPrefix(rows[2], "failed"))
	assert.Contains(t, rowWith(t, m, "✗ app: open · error[open_app_failed]: first try"), yellow)
	assert.Contains(t, rowWith(t, m, "✗ app: open · error[open_app_failed]: cannot open"), red)
	assert.NotContains(t, rowWith(t, m, "✗ app: open · error[open_app_failed]: cannot open"), yellow)
	assert.Contains(t, rowWith(t, m, "failed"), red)
}

func TestRethrownFailureWithANewMessageShowsTheFullRunLine(t *testing.T) {
	m := runAll(t, false, domain.Outcome{
		Status:  domain.RunError,
		Request: domain.RequestNotSent,
		Code:    "command_failed",
		Message: "config missing: run setup first",
		Step:    1,
	},
		domain.StepStarted{Step: 1, Kind: domain.StepShell, Label: "ls /nope"},
		domain.StepFinished{Step: 1, Status: domain.StepFailed, Duration: 1200 * time.Millisecond, Code: "command_failed", Message: "command exited with status 2"},
	)

	rows := runText(m)
	require.Len(t, rows, 2)
	assert.Contains(t, rowWith(t, m, "✗ shell: ls /nope"), red)
	assert.Regexp(t, `^error\[command_failed\]: config missing: run setup first · \d+ms$`, rows[1])
}

func TestClearDuringAStepStillShowsItsFinishedLine(t *testing.T) {
	m, step := runRecipe(t, false, domain.Outcome{
		Status:  domain.RunError,
		Request: domain.RequestAnswered,
		Code:    "open_app_failed",
		Message: "cannot open",
		Step:    1,
	},
		domain.StepStarted{Step: 1, Kind: domain.StepApp, Label: "open"},
		domain.StepFinished{Step: 1, Status: domain.StepFailed, Duration: 340 * time.Millisecond, Code: "open_app_failed", Message: "cannot open"},
	)

	step()
	m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
	step()
	step()

	rows := runText(m)
	require.GreaterOrEqual(t, len(rows), 2)
	rows = rows[len(rows)-2:]
	assert.Equal(t, "✗ app: open · error[open_app_failed]: cannot open · 340ms", rows[0])
	assert.Contains(t, rowWith(t, m, "✗ app: open"), red)
	assert.Regexp(t, runDuration, rows[1])
	assert.True(t, strings.HasPrefix(rows[1], "failed"))
}

func TestClearAfterTheEscapedStepShowsTheFullRunLine(t *testing.T) {
	m, step := runRecipe(t, false, domain.Outcome{
		Status:  domain.RunError,
		Request: domain.RequestAnswered,
		Code:    "open_app_failed",
		Message: "cannot open",
		Step:    1,
	},
		domain.StepStarted{Step: 1, Kind: domain.StepApp, Label: "open"},
		domain.StepFinished{Step: 1, Status: domain.StepFailed, Duration: 340 * time.Millisecond, Code: "open_app_failed", Message: "cannot open"},
	)

	step()
	step()
	m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
	step()

	rows := runText(m)
	require.NotEmpty(t, rows)
	assert.NotContains(t, rows, "✗ app: open · error[open_app_failed]: cannot open · 340ms")
	assert.Regexp(t, `^error\[open_app_failed\]: cannot open · \d+ms$`, rows[len(rows)-1])
	assert.Contains(t, rowWith(t, m, "error[open_app_failed]: cannot open"), red)
}

func TestRunLineReadsLikePlainOutput(t *testing.T) {
	tests := []struct {
		outcome domain.Outcome
		line    string
	}{
		{
			outcome: domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered, Message: "Downloaded privacy config version 1797151125340"},
			line:    `^Downloaded privacy config version 1797151125340 · \d+ms$`,
		},
		{
			outcome: domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered},
			line:    `^done · \d+ms$`,
		},
		{
			outcome: domain.Outcome{Status: domain.RunError, Request: domain.RequestAnswered, Code: "denied", Message: "no account"},
			line:    `^error\[denied\]: no account · \d+ms$`,
		},
		{
			outcome: domain.Outcome{Status: domain.RunCanceled, Request: domain.RequestUnanswered, Message: "context deadline exceeded"},
			line:    `^canceled: context deadline exceeded · the app may have run the action · \d+ms$`,
		},
	}
	for _, test := range tests {
		t.Run(string(test.outcome.Status), func(t *testing.T) {
			m := runAll(t, false, test.outcome)

			assert.Regexp(t, test.line, runText(m)[0])
		})
	}
}

func TestFailedRunWithoutAStepIsRed(t *testing.T) {
	m := runAll(t, false, domain.Outcome{Status: domain.RunTransportFailed, Request: domain.RequestNotSent, Code: "adb_failed", Message: "no device"})

	assert.Contains(t, rowWith(t, m, "transport_failed[adb_failed]: no device"), red)
}

func TestEscapedFailureKeepsUnansweredRequestState(t *testing.T) {
	m := runAll(t, false, domain.Outcome{
		Status:  domain.RunError,
		Request: domain.RequestUnanswered,
		Code:    "recipe_failed",
		Message: "broken pipe",
		Step:    1,
	},
		domain.StepStarted{Step: 1, Kind: domain.StepAction, Label: "app.login"},
		domain.StepFinished{Step: 1, Status: domain.StepFailed, Duration: 80 * time.Millisecond, Code: "recipe_failed", Message: "broken pipe"},
	)

	rows := runText(m)
	require.Len(t, rows, 2)
	assert.Regexp(t, `^failed · the app may have run the action · \d+ms$`, rows[1])
}

func TestFailedCommandShowsItsStandardErrorBeneath(t *testing.T) {
	m := runAll(t, false, domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered},
		domain.StepStarted{Step: 1, Kind: domain.StepShell, Label: "pm clear app"},
		domain.StepFinished{
			Step:     1,
			Status:   domain.StepFailed,
			Duration: 803 * time.Millisecond,
			Code:     "command_failed",
			Message:  "command exited with status 1",
			Command:  &domain.CommandResult{ExitCode: 1, Stderr: "Error: denied\nhint: root\n"},
		},
	)

	assert.Equal(t, []string{
		"✗ shell: pm clear app · exit 1 · 803ms",
		"    Error: denied",
		"    hint: root",
	}, runText(m)[:3])
	assert.Contains(t, rowWith(t, m, "✗ shell"), yellow)
	assert.NotContains(t, rowWith(t, m, "    Error: denied"), yellow)
}

func TestDataShowsLogAndResultDataUnderTheStep(t *testing.T) {
	m := runAll(t, true, domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered},
		domain.StepStarted{Step: 1, Kind: domain.StepAction, Label: "app.login"},
		domain.Log{Message: "signing in", Data: json.RawMessage(`{"attempt":1}`)},
		domain.StepFinished{Step: 1, Status: domain.StepOK, Duration: time.Second, Message: "signed in", Data: json.RawMessage(`{"user":"duck"}`)},
	)

	assert.Equal(t, []string{
		"✓ action: app.login · signed in · 1s",
		`    {"user":"duck"}`,
		"    signing in",
		`      {"attempt":1}`,
	}, runText(m)[:4])
}

func TestCanceledStepShowsCanceled(t *testing.T) {
	m := runAll(t, false, domain.Outcome{Status: domain.RunCanceled, Request: domain.RequestNotSent, Message: "canceled"},
		domain.StepStarted{Step: 1, Kind: domain.StepWait, Label: "1m00s"},
		domain.StepFinished{Step: 1, Status: domain.StepCanceled, Duration: 4200 * time.Millisecond},
	)

	rows := runText(m)
	require.Len(t, rows, 2)
	assert.Equal(t, "⊘ wait: 1m00s · canceled · 4.2s", rows[0])
	assert.Regexp(t, `^canceled: canceled · \d+ms$`, rows[1])
	assert.Contains(t, rowWith(t, m, "⊘ wait"), yellow)
	assert.Contains(t, rowWith(t, m, "canceled: canceled"), yellow)
	assert.NotContains(t, rowWith(t, m, "canceled: canceled"), red)
}

func TestStepLeftRunningWhenTheRunEndsShowsCanceled(t *testing.T) {
	m := runAll(t, false, domain.Outcome{Status: domain.RunCanceled, Request: domain.RequestNotSent, Message: "canceled"},
		domain.StepStarted{Step: 1, Kind: domain.StepWait, Label: "1m00s"},
	)

	assert.Regexp(t, `^⊘ wait: 1m00s · canceled · \d+ms$`, runText(m)[0])
}
