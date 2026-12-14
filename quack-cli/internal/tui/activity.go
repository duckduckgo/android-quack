package tui

import (
	"context"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbletea/v2"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
)

type activity struct {
	ctx     context.Context
	close   context.CancelFunc
	events  chan activityEvent
	outcome *domain.Outcome
	started time.Time
}

type activityEvent struct {
	generation uint64
	log        *domain.Log
	outcome    *domain.Outcome
	err        error
}

func (m *model) startActivity() tea.Cmd {
	if !m.prepared.Valid() || m.busy {
		return nil
	}
	prepared := m.prepared
	m.invalidate()
	m.screen = browseScreen
	m.busy = true
	// Keep event consumption alive after run cancellation so the cleanup outcome
	// can still reach the UI. Invalidating the activity ends both lifetimes.
	lifetime, closeActivity := context.WithCancel(m.ctx)
	a := &activity{ctx: lifetime, close: closeActivity, events: make(chan activityEvent, 64), started: time.Now()}
	m.log.add("\n" + selectedStyle.Render("› "+m.commandLine()))
	m.activity = a
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	app, gate, generation := m.app, m.gate, m.generation
	run := func() tea.Msg {
		defer cancel()
		select {
		case gate <- struct{}{}:
		case <-lifetime.Done():
			return nil
		}
		defer func() { <-gate }()
		outcome, err := app.Run(ctx, prepared, func(event domain.Event) error {
			var log domain.Log
			switch event := event.(type) {
			case domain.Log:
				log = event
				log.Data = append([]byte(nil), log.Data...)
			case domain.StepStarted:
				log = domain.Log{Message: string(event.Kind) + ": " + event.Label}
			default:
				// The activity log shows step starts only.
				return nil
			}
			select {
			case a.events <- activityEvent{generation: generation, log: &log}:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		// The outcome follows every accepted log, after runner-owned cleanup.
		select {
		case a.events <- activityEvent{generation: generation, outcome: &outcome, err: err}:
		case <-lifetime.Done():
		}
		return nil
	}
	return tea.Batch(run, waitActivity(a.ctx, a), m.spinner.Tick)
}

func waitActivity(ctx context.Context, a *activity) tea.Cmd {
	return func() tea.Msg {
		select {
		case event := <-a.events:
			return event
		case <-ctx.Done():
			return nil
		}
	}
}

func (m *model) receiveActivity(event activityEvent) tea.Cmd {
	if event.generation != m.generation || m.activity == nil {
		return nil
	}
	a := m.activity
	if event.log != nil {
		text := logText(event.log.Message)
		if m.preferences.ShowData {
			text += dataLines(event.log.Data)
		}
		m.log.add(text)
	}
	if event.outcome != nil {
		a.outcome = event.outcome
		m.busy = false
		m.cancel = nil
		text := logText(event.outcome.Message)
		if text == "" {
			text = "done"
		}
		if event.outcome.Status != domain.RunOK {
			text = string(event.outcome.Status) + ": " + text + " · remote=" + string(event.outcome.Remote)
			if event.outcome.Code != "" {
				text += " · " + event.outcome.Code
			}
			text = problemStyle.Render(text)
		}
		text += statusStyle.Render(" · " + time.Since(a.started).Round(time.Millisecond).String())
		if m.preferences.ShowData {
			text += dataLines(event.outcome.Data)
		}
		m.log.add(text)
	}
	if event.err != nil {
		m.message = event.err.Error()
	}
	if event.outcome != nil {
		return nil
	}
	return waitActivity(a.ctx, a)
}

func visibleText(text string) string {
	quoted := strconv.Quote(text)
	return strings.ReplaceAll(quoted[1:len(quoted)-1], `\"`, `"`)
}

type trackTick struct{}
type trackedDevices struct {
	targetVersion uint64
	target        domain.Target
	devices       []domain.Device
	err           error
}

func (m *model) trackLater() tea.Cmd {
	ctx := m.ctx
	return func() tea.Msg {
		timer := time.NewTimer(time.Second)
		defer timer.Stop()
		select {
		case <-timer.C:
			return trackTick{}
		case <-ctx.Done():
			return nil
		}
	}
}

func (m *model) track() tea.Cmd {
	ctx, cancel := context.WithTimeout(m.ctx, m.options.Timeout)
	app, gate, target, version := m.app, m.trackingGate, m.target, m.targetVersion
	return func() tea.Msg {
		defer cancel()
		select {
		case gate <- struct{}{}:
		case <-ctx.Done():
			return nil
		}
		defer func() { <-gate }()
		if ctx.Err() != nil {
			return nil
		}
		devices, err := app.Catalog.Discover(ctx)
		return trackedDevices{targetVersion: version, target: target, devices: devices, err: err}
	}
}

func (m *model) applyDevices(update trackedDevices) {
	if update.targetVersion != m.targetVersion || update.target != m.target {
		return
	}
	var selected pickRow
	rows, _ := m.pickerRows()
	if m.cursor < len(rows) {
		selected = rows[m.cursor]
	}
	// A failed listing keeps the last rows and the cursor; the picker shows the
	// failure above them, and the next good listing replaces them.
	m.discoveryErr = update.err
	if update.err == nil {
		m.devices = update.devices
		if m.screen == targetsScreen {
			m.keepPickerSelection(selected)
		}
	}
	if m.target == (domain.Target{}) {
		return
	}

	_, err := domain.SelectTarget(update.devices, m.target.Serial, m.target.Package)
	if update.err == nil && err == nil {
		return
	}
	if m.running() {
		if m.cancel != nil {
			m.cancel()
		}
	} else {
		m.invalidate()
	}
	m.prepared = runner.PreparedInvocation{}
	m.catalog = domain.Catalog{}
	m.message = "Target unavailable. Choose a target again with /device."
	if !m.targetUnavailable {
		m.log.add(problemStyle.Render(m.message))
	}
	m.targetUnavailable = true
}

func logText(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = visibleText(line)
	}
	return strings.Join(lines, "\n")
}
