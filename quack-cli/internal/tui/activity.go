package tui

import (
	"context"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/duckduckgo/android-quack/quack-cli/internal/steptext"
)

type activity struct {
	ctx     context.Context
	close   context.CancelFunc
	events  chan activityEvent
	outcome *domain.Outcome
	started time.Time
	step    *runningStep                   // The step running now, if any.
	failed  map[domain.StepID]finishedStep // Failed steps, so an escaped failure can restyle its line.
}

// runningStep is a step whose line shows a spinner until it finishes.
type runningStep struct {
	started domain.StepStarted
	at      time.Time
	entry   logEntry
}

// finishedStep is the unstyled text of a finished step's log entry.
type finishedStep struct {
	entry   logEntry
	line    string
	details string
}

type activityEvent struct {
	generation uint64
	event      domain.Event // Log, StepStarted, or StepFinished.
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
	a := &activity{
		ctx:     lifetime,
		close:   closeActivity,
		events:  make(chan activityEvent, 64),
		started: time.Now(),
		failed:  map[domain.StepID]finishedStep{},
	}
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
			// The UI reads data bytes after delivery returns, so it keeps its own copy.
			switch e := event.(type) {
			case domain.Log:
				e.Data = append([]byte(nil), e.Data...)
				event = e
			case domain.StepFinished:
				e.Data = append([]byte(nil), e.Data...)
				event = e
			}
			select {
			case a.events <- activityEvent{generation: generation, event: event}:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		// The outcome follows every accepted event, after runner-owned cleanup.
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
	switch e := event.event.(type) {
	case domain.Log:
		text := logText(e.Message)
		if m.preferences.ShowData {
			text += dataLines(e.Data)
		}
		if a.step != nil {
			text = steptext.Indent(text)
		}
		m.log.add(text)
	case domain.StepStarted:
		a.step = &runningStep{started: e, at: time.Now()}
		a.step.entry = m.log.add(m.runningLine(e))
	case domain.StepFinished:
		m.finishStep(e)
	}
	if event.outcome != nil {
		a.outcome = event.outcome
		m.busy = false
		m.cancel = nil
		if a.step != nil {
			// Delivery of the step's finish failed, so the canceled run stopped it.
			m.finishStep(domain.StepFinished{Step: a.step.started.Step, Status: domain.StepCanceled, Duration: time.Since(a.step.at)})
		}
		var text string
		if escaped, named := a.failed[event.outcome.Step]; named {
			// The step line already shows the reason.
			m.log.replace(escaped.entry, styledStep(problemStyle, escaped.line, escaped.details))
			text = "failed"
			if event.outcome.Remote == domain.RemoteUnknown {
				// The action may still have run in the app.
				text += " · remote=unknown"
			}
			text = problemStyle.Render(text)
		} else {
			text = logText(event.outcome.Message)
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
		}
		text += statusStyle.Render(" · " + domain.ShortDuration(time.Since(a.started)))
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

// runningLine shows a running step with the status line's spinner frame.
func (m *model) runningLine(started domain.StepStarted) string {
	started.Label = logText(started.Label)
	return steptext.Line(strings.TrimSpace(m.spinner.View()), started)
}

// tickStep moves the running step's spinner to the current frame.
func (m *model) tickStep() {
	if a := m.activity; a != nil && a.step != nil {
		a.step.entry = m.log.replace(a.step.entry, m.runningLine(a.step.started))
	}
}

// finishStep replaces the running step's line with its finished line, or adds the line when
// the step's start was not shown.
func (m *model) finishStep(finished domain.StepFinished) {
	a := m.activity
	started := domain.StepStarted{Step: finished.Step}
	var running *logEntry
	if a.step != nil && a.step.started.Step == finished.Step {
		started, running = a.step.started, &a.step.entry
	}
	a.step = nil
	line, details := steptext.Finished(started, finished)
	line, details = logText(line), logText(details)
	style := lipgloss.NewStyle()
	switch finished.Status {
	case domain.StepFailed:
		style = warningStyle
	case domain.StepOK:
		if m.preferences.ShowData && finished.Data != nil {
			details = steptext.Indent(logText(string(finished.Data)))
		}
	}
	text := styledStep(style, line, details)
	var entry logEntry
	if running != nil {
		entry = m.log.replace(*running, text)
	} else {
		entry = m.log.add(text)
	}
	if finished.Status == domain.StepFailed {
		a.failed[finished.Step] = finishedStep{entry: entry, line: line, details: details}
	}
}

// styledStep styles each line of a step line on its own, so lipgloss does not pad them to one
// width, and leaves the details beneath unstyled.
func styledStep(style lipgloss.Style, line string, details string) string {
	lines := strings.Split(line, "\n")
	for i, text := range lines {
		lines[i] = style.Render(text)
	}
	text := strings.Join(lines, "\n")
	if details != "" {
		text += "\n" + details
	}
	return text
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
