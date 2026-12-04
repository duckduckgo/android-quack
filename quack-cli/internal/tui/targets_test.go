package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/duckduckgo/android-quack/quack-cli/internal/android"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// discovery answers each Discover call with the next listing; the last repeats.
type discovery struct {
	mu       sync.Mutex
	listings []listing
}

type listing struct {
	devices []domain.Device
	err     error
}

func (d *discovery) Discover(ctx context.Context) ([]domain.Device, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	next := d.listings[0]
	if len(d.listings) > 1 {
		d.listings = d.listings[1:]
	}
	return next.devices, next.err
}

func (d *discovery) Describe(ctx context.Context, target domain.Target) (runner.Description, error) {
	return runner.Description{}, nil
}

var adbMissing = &android.Error{Op: "discover devices", Cause: &domain.TargetError{
	Code:  domain.AdbMissing,
	Cause: fmt.Errorf("adb devices -l: %w", &exec.Error{Name: "adb", Err: exec.ErrNotFound}),
}}

var pickerStates = map[string]listing{
	"no-devices":   {},
	"adb-missing":  {err: adbMissing},
	"unauthorized": {devices: []domain.Device{{Serial: "R58M12345", State: domain.DeviceUnauthorized}}},
	"no-app":       {devices: []domain.Device{{Serial: "emulator-5554", Model: "Pixel 7", State: domain.DeviceReady}}},
	"mixed": {devices: []domain.Device{
		{Serial: "emulator-5554", Model: "Pixel 8", State: domain.DeviceReady, Packages: []string{"com.example.one", "com.example.two"}},
		{Serial: "emulator-5556", Model: "Pixel 7", State: domain.DeviceReady},
		{Serial: "R58M12345", State: domain.DeviceUnauthorized},
	}},
}

// startPicker runs the session's first discovery against the listings.
func startPicker(t *testing.T, listings ...listing) *model {
	t.Helper()
	m := newModel(context.Background(), runner.Runner{Catalog: &discovery{listings: listings}}, Options{Version: "dev"})
	t.Cleanup(m.invalidate)
	m.Update(m.discover()())
	return m
}

func TestRenderedPickerFrames(t *testing.T) {
	for _, size := range [][2]int{{100, 30}, {80, 24}, {40, 12}, {24, 8}} {
		for state, listing := range pickerStates {
			name := fmt.Sprintf("%dx%d-picker-%s", size[0], size[1], state)
			t.Run(name, func(t *testing.T) {
				m := startPicker(t, listing)
				m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				content := m.View().Content
				if dir := os.Getenv("QUACK_CAPTURE_DIR"); dir != "" {
					require.NoError(t, os.WriteFile(filepath.Join(dir, "cli2-after-"+name+".ansi"), []byte(content), 0o644))
				}
				expected, err := os.ReadFile(filepath.Join("testdata", name+".ansi"))
				require.NoError(t, err)
				assert.Equal(t, terminalCells(string(expected), size[0], size[1]), terminalCells(content, size[0], size[1]))
			})
		}
	}
}

func TestPickerExplainsEachUnusableTarget(t *testing.T) {
	tests := map[string][]string{
		"no-devices":  {"Waiting for a device…", "Start an emulator or connect a phone with USB debugging on"},
		"adb-missing": {"adb not found", "Install Android SDK platform-tools and put adb on your PATH"},
		"unauthorized": {
			"Waiting for a usable device…",
			"Accept the USB debugging prompt on the device",
			"R58M12345   unauthorized · accept the USB debugging prompt on the device",
		},
		"no-app": {
			"Waiting for a usable device…",
			"Install a debug build that includes com.duckduckgo:android-quack",
			"Pixel 7 · emulator-5554   no app with Quack · install a debug build that includes com.duckduckgo:android-quack",
		},
		"mixed": {
			"▸ Pixel 8 · emulator-5554   2 apps",
			"Pixel 7 · emulator-5556   no app with Quack · install a debug build",
			"R58M12345                 unauthorized · accept the USB debugging prompt on the device",
		},
	}
	states := maps.Clone(pickerStates)
	states["adb-failed"] = listing{err: &android.Error{Op: "discover devices", Cause: &domain.TargetError{
		Code:  domain.AdbFailed,
		Cause: errors.New(`malformed adb device listing: "error: cannot connect to daemon"`),
	}}}
	tests["adb-failed"] = []string{
		"Couldn't list devices",
		"Try adb kill-server",
		`malformed adb device listing: "error: cannot connect to daemon"`,
	}
	for state, lines := range tests {
		t.Run(state, func(t *testing.T) {
			m := startPicker(t, states[state])
			m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
			content := ansi.Strip(m.View().Content)
			for _, line := range lines {
				assert.Contains(t, content, line)
			}
			assert.NotContains(t, content, "no device\n")
		})
	}
}

func TestPickerFooterListsOnlyWorkingKeys(t *testing.T) {
	waiting := startPicker(t, pickerStates["unauthorized"])
	assert.Equal(t, "waiting for a device · ctrl+c quit", waiting.footer())
	_, cmd := waiting.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	assert.Nil(t, cmd)
	assert.Equal(t, targetsScreen, waiting.screen)

	choosing := startPicker(t, pickerStates["mixed"])
	assert.Equal(t, "enter choose · ↑↓ select · esc back · ctrl+c cancel/quit", choosing.footer())

	connected := sampleBrowser(t)
	connected.app.Catalog = &discovery{listings: []listing{pickerStates["unauthorized"]}}
	connected.Update(connected.executeCommand("/device")())
	assert.Equal(t, "waiting for a device · esc back · ctrl+c quit", connected.footer())
	connected.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	assert.Equal(t, browseScreen, connected.screen)
}

func TestAppListExplainsMissingApp(t *testing.T) {
	m := startPicker(t, pickerStates["mixed"])
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.Equal(t, "emulator-5554", m.pickerDevice)
	m.Update(trackedDevices{targetVersion: m.targetVersion, devices: []domain.Device{
		{Serial: "emulator-5554", Model: "Pixel 8", State: domain.DeviceReady},
	}})
	content := ansi.Strip(m.View().Content)

	assert.Contains(t, content, "No app with Quack found")
	assert.Contains(t, content, "Install a debug build that includes com.duckduckgo:android-quack")
	assert.Equal(t, "waiting for an app · esc back · ctrl+c quit", m.footer())
}

// TestPickerRecoversAndConnects polls through the real tracking loop: once adb
// or a device appears, the picker connects to the only target on its own.
func TestPickerRecoversAndConnects(t *testing.T) {
	ready := listing{devices: []domain.Device{
		{Serial: "emulator-5554", State: domain.DeviceReady, Packages: []string{"com.example.debug"}},
	}}
	for name, first := range map[string]listing{"adb installed": pickerStates["adb-missing"], "device connected": {}} {
		t.Run(name, func(t *testing.T) {
			m := startPicker(t, first, first, ready)
			require.NotNil(t, m.pickerGuidance())

			_, cmd := m.Update(m.track()())
			require.NotNil(t, cmd)
			assert.Equal(t, targetsScreen, m.screen)
			assert.NotNil(t, m.pickerGuidance())

			m.Update(m.track()())
			assert.Equal(t, browseScreen, m.screen)
			assert.Equal(t, domain.Target{Serial: "emulator-5554", Package: "com.example.debug"}, m.target)
		})
	}
}
