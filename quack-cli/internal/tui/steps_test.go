package tui

import (
	"context"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type scriptedRecipe struct{ events []domain.Event }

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
	return domain.Outcome{Status: domain.RunOK, Remote: domain.RemoteNotSent, Message: "complete"}, nil
}

func (r scriptedRecipe) Close() error { return nil }

func TestActivityShowsStepStartsAndLogs(t *testing.T) {
	recipe := capability(t, domain.RecipeKind)
	local, err := domain.NewCatalog([]domain.Capability{recipe})
	require.NoError(t, err)
	m := browser(t, recipe, nil)
	m.app.Catalog = catalogClient{devices: []domain.Device{
		{Serial: "device-1", State: domain.DeviceReady, Packages: []string{"com.example.debug"}},
	}}
	m.app.LocalCatalog = func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
		return runner.LocalCapabilities{Catalog: local, Recipes: scriptedRecipe{events: []domain.Event{
			domain.StepStarted{Step: 1, Kind: domain.StepShell, Label: "pm clear app"},
			domain.Log{Message: "inside"},
			domain.StepFinished{Step: 1, Status: domain.StepOK, Duration: time.Second},
		}}}, nil
	}
	prepare := m.prepare()
	m.Update(prepare())
	require.True(t, m.prepared.Valid())
	batch := m.startActivity()().(tea.BatchMsg)
	go batch[0]()

	for next := batch[1]; next != nil; {
		_, next = m.Update(next())
	}

	view := m.View().Content
	assert.Contains(t, view, "shell: pm clear app")
	assert.Contains(t, view, "inside")
	assert.Contains(t, view, "complete")
	assert.Equal(t, domain.RunOK, m.activity.outcome.Status)
}
