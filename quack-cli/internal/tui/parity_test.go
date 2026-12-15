package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sampleBrowser(t *testing.T) *model {
	t.Helper()
	specs := []domain.CapabilitySpec{
		{Description: "Say hello"},
		{Description: "Show the parsed value of each param type"},
		{Description: "Create the account"},
		{Description: "Delete the account"},
		{Description: "Print the account each time it changes, until stopped"},
		{Description: "Count to 50"},
	}
	names := []string{"app.greet", "app.params", "account.create", "account.delete", "account.watch", "app.count"}
	var capabilities []domain.Capability
	for i, spec := range specs {
		id, err := domain.NewCapabilityID(domain.ActionKind, names[i])
		require.NoError(t, err)
		spec.ID = id
		spec.Source = "sample app"
		value, err := domain.NewCapability(spec)
		require.NoError(t, err)
		capabilities = append(capabilities, value)
	}
	catalog, err := domain.NewCatalog(capabilities)
	require.NoError(t, err)
	devices := []domain.Device{
		{Serial: "emulator-5554", Model: "Pixel 8", State: domain.DeviceReady, Packages: []string{"com.duckduckgo.quack.sample"}},
	}
	app := runner.Runner{Catalog: catalogClient{catalog: catalog, devices: devices, appVersion: "1.0"}}
	m := newModel(context.Background(), app, Options{Version: "dev"})
	m.screen = browseScreen
	m.devices = devices
	m.target = domain.Target{Serial: "emulator-5554", Package: "com.duckduckgo.quack.sample"}
	m.receiveIO(ioResult{operation: "describe", description: runner.Description{Catalog: catalog, AppVersion: "1.0"},
		preferences: Preferences{GroupNamespaces: true}})
	t.Cleanup(m.invalidate)
	return m
}

func TestRenderedFrames(t *testing.T) {
	for _, size := range [][2]int{{100, 30}, {80, 24}, {40, 12}, {24, 8}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := sampleBrowser(t)
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			capture := func(state string) {
				name := fmt.Sprintf("%dx%d-%s", size[0], size[1], state)
				expected, err := os.ReadFile(filepath.Join("testdata", name+".ansi"))
				require.NoError(t, err)
				content := m.View().Content
				assert.Equal(t, terminalCells(string(expected), size[0], size[1]), terminalCells(content, size[0], size[1]))
				if dir := os.Getenv("QUACK_CAPTURE_DIR"); dir != "" {
					require.NoError(
						t,
						os.WriteFile(
							filepath.Join(dir, fmt.Sprintf("cli2-after-%dx%d-%s.ansi", size[0], size[1], state)),
							[]byte(content),
							0o644,
						),
					)
				}
			}

			capture("idle")
			m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
			capture("browse")
			m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
			capture("group")
			m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
			m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
			capture("commands")
		})
	}
}

func TestTypingSearchesWithoutEnteringSearchMode(t *testing.T) {
	m := sampleBrowser(t)

	m.Update(tea.KeyPressMsg{Code: 'a', Text: "acw"})
	content := ansi.Strip(m.View().Content)

	assert.Contains(t, content, "▸ account.watch")
	assert.Contains(t, content, "> acw")
	assert.NotContains(t, content, "account.create")
}

func TestEscClosesChoicesWithoutQuittingOrErasingHistory(t *testing.T) {
	m := sampleBrowser(t)
	m.log.add("saved result")
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})

	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	content := ansi.Strip(m.View().Content)

	assert.Nil(t, cmd)
	assert.Contains(t, content, "saved result")
	assert.Contains(t, content, "type to search · ↑ browse")
	assert.NotContains(t, content, "▸ account.")
}

func TestPageAndWheelScrollWhileBrowsingAndEndFollowsOutput(t *testing.T) {
	m := sampleBrowser(t)
	for i := range 80 {
		m.log.add(fmt.Sprintf("line %02d", i))
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})

	m.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
	page := ansi.Strip(m.View().Content)
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	wheel := ansi.Strip(m.View().Content)
	m.log.add("new output")
	held := ansi.Strip(m.View().Content)
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	newest := ansi.Strip(m.View().Content)

	assert.Contains(t, page, "line 44")
	assert.Contains(t, wheel, "line 41")
	assert.Contains(t, held, "line 41")
	assert.NotContains(t, held, "new output")
	assert.Contains(t, newest, "new output")
	assert.NotContains(t, newest, "scrolled back")
}

func TestMouseReleaseCopiesExactTextWithoutSoftWrapNewlines(t *testing.T) {
	m := sampleBrowser(t)
	m.Update(tea.WindowSizeMsg{Width: 24, Height: 12})
	m.log.clear()
	m.log.add("first line wraps across the viewport\nsecond")
	copied := make(chan string, 1)
	m.clipboard = func(text string) error { copied <- text; return nil }

	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 6, Y: 0})
	m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: 5, Y: 2})
	marked := ansi.Strip(m.View().Content)
	_, cmd := m.Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: 5, Y: 2})
	require.NotNil(t, cmd)
	batch := cmd().(tea.BatchMsg)
	batch[1]()

	assert.Equal(t, "line wraps across the viewport\nsecond", <-copied)
	assert.Contains(t, marked, "first line wraps across ")
	assert.Contains(t, m.notice, "copied 37 characters")
}

func TestMouseCannotSelectThroughChoiceOverlay(t *testing.T) {
	m := sampleBrowser(t)
	m.log.clear()
	for i := range 50 {
		m.log.add(fmt.Sprintf("line %02d", i))
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})

	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 0, Y: 23})
	m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: 8, Y: 23})
	_, cmd := m.Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: 8, Y: 23})

	assert.Nil(t, cmd)
	assert.Nil(t, m.log.marked)
}

func TestPreviewAfterCanceledRunPreparationDoesNotExecute(t *testing.T) {
	m := browser(t, capability(t, domain.ActionKind, domain.ParameterSpec{Name: "label", Kind: domain.StringKind}), nil)
	pending := m.prepareAndRun()
	stale := pending()
	m.Update(tea.PasteMsg{Content: "changed"})
	m.Update(stale)

	preview := m.prepare()
	_, cmd := m.Update(preview())

	assert.Nil(t, cmd)
	assert.True(t, m.prepared.Valid())
	assert.NotContains(t, ansi.Strip(m.View().Content), "Prepared.")
	assert.NotContains(t, ansi.Strip(m.View().Content), "› run debug.inspect --kind action label=\"changed\"\ndone")
}

func TestAppPickerEscReturnsToDevices(t *testing.T) {
	m := sampleBrowser(t)
	discover := m.executeCommand("/app")
	m.Update(discover())
	before := ansi.Strip(m.View().Content)

	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	after := ansi.Strip(m.View().Content)

	assert.Contains(t, before, "> pick an app")
	assert.Contains(t, before, "▸ com.duckduckgo.quack.sample")
	assert.Contains(t, after, "> pick a device")
	assert.Contains(t, after, "Pixel 8 · emulator-5554")
}

func TestTrackingKeepsReadyDeviceSelectionAmongUnavailableDevices(t *testing.T) {
	m := sampleBrowser(t)
	m.target = domain.Target{}
	m.screen = targetsScreen
	m.devices = []domain.Device{
		{Serial: "offline", State: domain.DeviceOffline},
		{Serial: "unauthorized", State: domain.DeviceUnauthorized},
		{Serial: "ready", State: domain.DeviceReady, Packages: []string{"app.one", "app.two"}},
	}
	m.keepPickerSelection(pickRow{})

	m.applyDevices(trackedDevices{devices: m.devices})
	selected := ansi.Strip(m.View().Content)
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	apps := ansi.Strip(m.View().Content)

	assert.Contains(t, selected, "▸ ready")
	assert.Nil(t, cmd)
	assert.Contains(t, apps, "▸ app.one")
	assert.Contains(t, apps, "> pick an app")
}

func TestUnavailableTargetAddsOneHistoryWarning(t *testing.T) {
	m := sampleBrowser(t)
	update := trackedDevices{target: m.target}

	m.applyDevices(update)
	m.applyDevices(update)
	m.applyDevices(update)
	content := ansi.Strip(m.View().Content)

	assert.Equal(t, 1, strings.Count(content, "Target unavailable."))
}

func TestUnavailableTargetSuggestsTheCommandThatHelps(t *testing.T) {
	cases := []struct {
		name   string
		state  domain.DeviceState
		advice string
	}{
		{"app gone from a ready device", domain.DeviceReady, "Choose another app with /app or device with /device."},
		{"device offline", domain.DeviceOffline, "Choose another device with /device."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := sampleBrowser(t)

			m.applyDevices(trackedDevices{target: m.target, devices: []domain.Device{{Serial: m.target.Serial, State: tc.state}}})

			assert.Equal(t, "Target unavailable. "+tc.advice, m.message)
		})
	}
}

func TestHintsOpenUpwardAndAcceptAnExplicitListValue(t *testing.T) {
	value := capability(
		t,
		domain.ActionKind,
		domain.ParameterSpec{Name: "regions", Kind: domain.StringListKind, Hints: []string{"eu", "us"}},
	)
	m := browser(t, value, nil)

	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m.Update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModAlt})
	prepare := m.prepare()
	m.Update(prepare())

	require.True(t, m.prepared.Valid())
	list, present := m.prepared.Invocation().Arguments()["regions"].Value.AsStringList()
	assert.True(t, present)
	assert.Equal(t, []string{"eu"}, list)
}

func TestEnterRunsTheSelectedCapabilityAndRetainsOutputAfterBrowsing(t *testing.T) {
	m := sampleBrowser(t)
	var calls []string
	m.app.Executor = actionExecutor(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		calls = append(calls, invocation.Capability().ID().Name())
		if err := onLog(domain.Log{Message: "execution log"}); err != nil {
			return domain.Outcome{}, &runner.ExecutionFailure{Cause: err}
		}
		return domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered, Message: "execution complete"}, nil
	})
	m.Update(tea.PasteMsg{Content: "account.delete"})

	_, prepare := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, prepare)
	_, start := m.Update(prepare())
	require.NotNil(t, start)
	commands := start().(tea.BatchMsg)
	run := commands[0]().(tea.BatchMsg)
	run[0]()
	_, next := m.Update(run[1]())
	m.Update(next())
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	content := ansi.Strip(m.View().Content)

	assert.Equal(t, []string{"account.delete"}, calls)
	assert.Contains(t, content, "› run account.delete --kind action")
	assert.Contains(t, content, "execution log\nexecution complete")
	assert.Contains(t, content, "type to search · ↑ browse")
}

func TestCancelingDevicePickerKeepsTheConnectedCatalog(t *testing.T) {
	m := sampleBrowser(t)
	cmd := m.executeCommand("/device")
	m.Update(cmd())

	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	content := ansi.Strip(m.View().Content)

	assert.Contains(t, content, "▸ account.")
	assert.NotContains(t, content, "pick a device")
}

func terminalCells(content string, width int, height int) []uv.Cell {
	screen := uv.NewScreenBuffer(width, height)
	uv.NewStyledString(content).Draw(screen, screen.Bounds())
	cells := make([]uv.Cell, width*height)
	for y := range height {
		for x := range width {
			if cell := screen.CellAt(x, y); cell != nil {
				cells[y*width+x] = *cell
			}
		}
	}
	return cells
}
