package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbletea/v2"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/sahilm/fuzzy"
)

type choice struct {
	id          string
	description string
	capability  domain.Capability
	command     bool
	group       bool
	matched     []int
}

type noticeEnded uint64

var commands = []choice{
	{id: "/cancel", description: "Cancel the running action", command: true},
	{id: "/clear", description: "Clear the log", command: true},
	{id: "/exit", description: "Cancel the run and exit", command: true},
	{id: "/open", description: "Show the app's main screen", command: true},
	{id: "/app", description: "Pick another app on this device", command: true},
	{id: "/device", description: "Pick another device", command: true},
	{id: "/reload", description: "Ask the app for its actions and read its recipes again", command: true},
	{id: "/data", description: "Show or hide the structured data of logs and results", command: true},
}

func (m *model) running() bool { return m.activity != nil && m.activity.outcome == nil }

func (m *model) invalidatePreparation() {
	m.problems = nil
	if m.running() {
		m.prepared = runner.PreparedInvocation{}
		return
	}
	m.invalidate()
}

func (m *model) showNotice(text string) tea.Cmd {
	m.notice = text
	m.noticeVersion++
	version := m.noticeVersion
	return tea.Tick(2*time.Second, func(at time.Time) tea.Msg { return noticeEnded(version) })
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.log.resize(m.width, m.logHeight())
		m.resizeQuery()
		for i := range m.fields {
			m.fields[i].editor.SetWidth(m.fieldWidth())
		}
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			m.log.scroll(3)
		case tea.MouseWheelDown:
			m.log.scroll(-3)
		}
	case tea.MouseClickMsg:
		return m, m.click(msg)
	case tea.MouseMotionMsg:
		m.drag(msg)
	case tea.MouseReleaseMsg:
		return m, m.release()
	case spinner.TickMsg:
		if m.running() {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
	case noticeEnded:
		if uint64(msg) == m.noticeVersion {
			m.notice = ""
		}
	case trackTick:
		return m, m.track()
	case trackedDevices:
		m.applyDevices(msg)
		if msg.err == nil && m.screen == targetsScreen && m.target == (domain.Target{}) && !m.busy && !m.manualPicker {
			target, err := domain.SelectTargetWithFallback(m.devices, m.options.Serial, m.options.Package, m.app.DeviceFallback)
			if err == nil {
				return m, tea.Batch(m.describe(target), m.trackLater())
			}
		}
		return m, m.trackLater()
	case activityEvent:
		return m, m.receiveActivity(msg)
	case ioResult:
		return m, m.receiveIO(msg)
	case tea.KeyPressMsg:
		m.log.marked = nil
		return m, m.press(msg)
	default:
		if m.screen == formScreen && !m.palette {
			return m, m.editField(msg)
		}
		before := m.query.Value()
		var cmd tea.Cmd
		m.query, cmd = m.query.Update(msg)
		if m.query.Value() != before {
			m.cursor = 0
			m.browsing = false
			m.group = ""
			if m.screen == targetsScreen && strings.HasPrefix(m.query.Value(), "/") {
				m.palette = true
			}
		}
		return m, cmd
	}
	return m, nil
}

func (m *model) receiveIO(msg ioResult) tea.Cmd {
	if msg.generation != m.generation {
		return nil
	}
	m.busy = false
	if msg.operation == "discover" {
		// The picker explains a failed listing and updates as tracking polls.
		m.discoveryErr = msg.err
		if msg.err != nil {
			m.devices = nil
			return nil
		}
	}
	if msg.err != nil {
		m.message = msg.err.Error()
		m.log.add(problemStyle.Render(m.message))
		var arguments *domain.ArgumentError
		if errors.As(msg.err, &arguments) {
			m.problems = arguments.Problems
			if m.screen == formScreen && len(arguments.Problems) > 0 {
				for i, f := range m.fields {
					if f.parameter.Name() == arguments.Problems[0].Parameter {
						m.cursor = i
						return m.focusField()
					}
				}
			}
		}
		return nil
	}
	switch msg.operation {
	case "discover":
		m.devices = msg.devices
		serial, pkg, fallback := m.pickerFilter()
		target, problem := domain.SelectTargetWithFallback(msg.devices, serial, pkg, fallback)
		if problem == nil && !m.manualPicker {
			return m.describe(target)
		}
		selected := pickRow{serial: m.target.Serial}
		if m.pickerDevice != "" {
			selected.pkg = m.target.Package
		}
		m.keepPickerSelection(selected)
	case "describe":
		m.catalog = msg.description.Catalog
		m.appVersion = msg.description.AppVersion
		m.resizeQuery()
		if msg.groupingVersion != m.groupingVersion {
			msg.preferences.GroupNamespaces = m.preferences.GroupNamespaces
		}
		if m.options.ShowData || msg.dataVersion != m.dataVersion {
			msg.preferences.ShowData = m.preferences.ShowData
		}
		m.preferences = msg.preferences
		where := m.target.Serial
		for _, device := range m.devices {
			if device.Serial == m.target.Serial && device.Model != "" {
				where = device.Model + " · " + where
			}
		}
		m.log.add(statusStyle.Render("switched to " + m.target.Package + " on " + where))
		for _, warning := range m.preferences.Warnings {
			m.log.add(problemStyle.Render("Warning: " + warning))
		}
		return m.query.Focus()
	case "open":
		m.log.add(statusStyle.Render("showed the app's main screen"))
	case "prepare":
		m.prepared = msg.prepared
		if msg.execute {
			cmd := m.startActivity()
			m.screen = browseScreen
			m.clearPrompt()
			return tea.Batch(cmd, m.query.Focus())
		}
		m.message = ""
	}
	return nil
}

func (m *model) press(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	switch key {
	case "pgup":
		m.log.scroll(m.logHeight())
		return nil
	case "pgdown":
		m.log.scroll(-m.logHeight())
		return nil
	case "end":
		if m.log.scrolled > 0 {
			m.log.scrolled = 0
			return nil
		}
	case "ctrl+l":
		m.log.clear()
		m.log.add(header(m.options.Version))
		return nil
	case "ctrl+c":
		if m.running() {
			m.cancel()
			return m.showNotice("canceling…")
		}
		if m.screen == formScreen {
			m.screen = browseScreen
			m.invalidatePreparation()
			m.cursor = m.formReturnCursor
			return m.query.Focus()
		}
		if m.clearPrompt() {
			return nil
		}
		if time.Now().Before(m.quitUntil) {
			m.invalidate()
			return tea.Quit
		}
		m.quitUntil = time.Now().Add(2 * time.Second)
		return m.showNotice("press ctrl+c again to quit")
	case "ctrl+d":
		if m.screen != formScreen && m.query.Value() == "" {
			m.invalidate()
			return tea.Quit
		}
	}
	if m.screen == formScreen && !m.palette {
		return m.formKey(msg)
	}
	if key == "ctrl+k" {
		m.palette = !m.palette
		m.clearPrompt()
		if m.palette {
			m.query.SetValue("/")
		}
		return m.query.Focus()
	}
	if key == "ctrl+r" {
		return m.executeCommand("/reload")
	}
	if key == "ctrl+o" {
		return m.executeCommand("/open")
	}
	if key == "esc" {
		if m.screen == targetsScreen && !m.palette {
			return m.pickerKey(msg)
		}
		m.palette = false
		m.clearPrompt()
		return nil
	}
	if m.screen == targetsScreen && !m.palette {
		return m.pickerKey(msg)
	}
	switch key {
	case "up", "ctrl+p":
		if !m.promptOpen() {
			m.browsing = true
			return nil
		}
		choices, _ := m.choices()
		m.cursor = min(max(0, len(choices)-1), m.cursor+1)
		return nil
	case "down", "ctrl+n":
		if m.browsing && m.query.Value() == "" && m.cursor == 0 {
			m.browsing = false
			m.group = ""
		}
		m.cursor = max(0, m.cursor-1)
		return nil
	case "right":
		choices, _ := m.choices()
		if m.promptOpen() && m.cursor < len(choices) && choices[m.cursor].group {
			m.group = choices[m.cursor].id
			m.cursor = 0
			return nil
		}
	case "left", "backspace":
		if m.group != "" && m.query.Value() == "" {
			group := m.group
			m.group = ""
			m.cursor = 0
			choices, _ := m.choices()
			m.cursor = max(0, slices.IndexFunc(choices, func(c choice) bool { return c.group && c.id == group }))
			return nil
		}
	case "enter", "tab":
		choices, _ := m.choices()
		if !m.promptOpen() || m.cursor >= len(choices) {
			return nil
		}
		c := choices[m.cursor]
		if c.group {
			m.group = c.id
			m.cursor = 0
			return nil
		}
		if c.command {
			m.palette = false
			m.clearPrompt()
			return m.executeCommand(c.id)
		}
		if m.running() {
			return m.showNotice("cancel the running action first (ctrl+c)")
		}
		cmd := m.open(c.capability)
		if len(c.capability.Parameters()) == 0 && key == "enter" {
			return m.prepareAndRun()
		}
		return cmd
	}
	before := m.query.Value()
	var cmd tea.Cmd
	m.query, cmd = m.query.Update(msg)
	if before != m.query.Value() {
		m.cursor = 0
		m.browsing = false
		m.group = ""
	}
	return cmd
}

func (m *model) clearPrompt() bool {
	had := m.promptOpen()
	m.query.SetValue("")
	m.cursor = 0
	m.browsing = false
	m.group = ""
	return had
}

func (m *model) promptOpen() bool { return m.browsing || m.query.Value() != "" || m.palette }

func (m *model) choices() ([]choice, int) {
	var all []choice
	text := strings.TrimSpace(m.query.Value())
	if strings.HasPrefix(text, "/") || m.palette {
		all = slices.Clone(commands)
		if m.palette {
			all = append(all, choice{id: "/group", description: "Toggle namespace grouping", command: true})
		}
	} else {
		// Recipes precede actions when their names are equal.
		for _, kind := range []domain.CapabilityKind{domain.RecipeKind, domain.ActionKind} {
			for _, c := range m.catalog.All() {
				if c.ID().Kind() == kind {
					all = append(all, choice{id: c.ID().Name(), description: c.Description(), capability: c})
				}
			}
		}
	}
	total := len(all)
	if text == "" && m.browsing && !m.palette {
		slices.SortStableFunc(all, func(a choice, b choice) int { return strings.Compare(a.id, b.id) })
		if m.group != "" {
			return slices.DeleteFunc(all, func(c choice) bool { return !strings.HasPrefix(c.id, m.group) }), total
		}
		if m.preferences.GroupNamespaces {
			sizes := map[string]int{}
			for _, c := range all {
				if ns := namespace(c.id); ns != "" {
					sizes[ns]++
				}
			}
			var rows []choice
			for _, c := range all {
				ns := namespace(c.id)
				if ns == "" || sizes[ns] < 2 {
					rows = append(rows, c)
				} else if !slices.ContainsFunc(rows, func(row choice) bool { return row.group && row.id == ns }) {
					rows = append(rows, choice{id: ns, description: fmt.Sprint(sizes[ns]), group: true})
				}
			}
			return rows, total
		}
		return all, total
	}
	if text == "" || text == "/" {
		return all, total
	}
	ids := make([]string, len(all))
	for i, c := range all {
		ids[i] = c.id
	}
	var matches []choice
	for _, match := range find(text, ids) {
		c := all[match.Index]
		c.matched = match.MatchedIndexes
		matches = append(matches, c)
	}
	return matches, total
}

func namespace(name string) string {
	if i := strings.IndexByte(name, '.'); i >= 0 {
		return name[:i+1]
	}
	return ""
}

func (m *model) executeCommand(command string) tea.Cmd {
	switch command {
	case "/exit":
		m.invalidate()
		return tea.Quit
	case "/cancel":
		if m.running() {
			m.cancel()
			return m.showNotice("canceling…")
		}
	case "/clear":
		m.log.clear()
		m.log.add(header(m.options.Version))
	case "/data":
		m.preferences.ShowData = !m.preferences.ShowData
		m.dataVersion++
		text := "hiding the structured data of logs and results"
		if m.preferences.ShowData {
			text = "showing the structured data of logs and results"
		}
		m.log.add(statusStyle.Render(text))
	case "/group":
		m.preferences.GroupNamespaces = !m.preferences.GroupNamespaces
		m.groupingVersion++
	case "/open":
		if m.app.Platform == nil || m.target == (domain.Target{}) {
			return m.showNotice("choose an app first")
		}
		if m.busy {
			return m.showNotice("wait for the current operation")
		}
		app, target := m.app, m.target
		return m.operation("open", func(ctx context.Context) ioResult { return ioResult{err: app.Platform.Open(ctx, target)} })
	case "/device", "/app", "/reload":
		if m.running() {
			return m.showNotice("cancel the running action first (ctrl+c)")
		}
		if command == "/reload" && m.target != (domain.Target{}) {
			return m.describe(m.target)
		}
		serial := m.target.Serial
		m.manualPicker = true
		cmd := m.discover()
		if command == "/app" && serial != "" {
			m.pickerDevice = serial
			m.query.Placeholder = "pick an app"
		}
		return cmd
	}
	return nil
}

func (m *model) prepareAndRun() tea.Cmd {
	if m.running() {
		return m.showNotice("cancel the running action first (ctrl+c)")
	}
	prepare := m.prepare()
	return func() tea.Msg {
		result := prepare().(ioResult)
		result.execute = true
		return result
	}
}

func (m *model) formKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	switch key {
	case "esc":
		if m.cursor < len(m.fields) && m.fields[m.cursor].selectedHint >= 0 {
			m.fields[m.cursor].selectedHint = -1
			return nil
		}
		m.screen = browseScreen
		m.invalidatePreparation()
		m.cursor = m.formReturnCursor
		return m.query.Focus()
	case "tab":
		m.cursor = min(max(0, len(m.fields)-1), m.cursor+1)
		return m.focusField()
	case "shift+tab":
		m.cursor = max(0, m.cursor-1)
		return m.focusField()
	case "up", "down", "ctrl+p", "ctrl+n":
		if m.cursor < len(m.fields) {
			f := &m.fields[m.cursor]
			hints := fieldHints(*f)
			if len(f.parameter.Hints()) > 0 {
				if key == "up" || key == "ctrl+p" {
					f.selectedHint = min(len(hints)-1, f.selectedHint+1)
				} else {
					f.selectedHint = max(-1, f.selectedHint-1)
				}
			} else {
				if key == "up" || key == "ctrl+p" {
					m.cursor = max(0, m.cursor-1)
				} else {
					m.cursor = min(len(m.fields)-1, m.cursor+1)
				}
				return m.focusField()
			}
		}
		return nil
	case "ctrl+r":
		if m.prepared.Valid() {
			cmd := m.startActivity()
			m.screen = browseScreen
			m.clearPrompt()
			return tea.Batch(cmd, m.query.Focus())
		}
		return m.prepareAndRun()
	case "enter":
		if m.cursor < len(m.fields) {
			f := &m.fields[m.cursor]
			hints := fieldHints(*f)
			if f.selectedHint >= 0 && f.selectedHint < len(hints) {
				m.acceptHint(hints[f.selectedHint].Str)
				f.selectedHint = -1
			}
		}
		if m.cursor >= len(m.fields)-1 {
			return m.prepareAndRun()
		}
		m.cursor++
		return m.focusField()
	case "ctrl+o":
		if m.cursor < len(m.fields) {
			m.fields[m.cursor].override = !m.fields[m.cursor].override
			m.invalidatePreparation()
			m.resolve()
			return m.focusField()
		}
	}
	if m.cursor >= len(m.fields) {
		return nil
	}
	f := &m.fields[m.cursor]
	if !f.override {
		// Typing replaces the fallback. Ctrl+o is still available for an explicit empty value.
		if msg.Text == "" && key != "alt+h" && key != "left" && key != "right" && key != "space" {
			return nil
		}
		f.override = true
		f.editor.Focus()
	}
	if key == "alt+h" && len(f.parameter.Hints()) > 0 {
		hints := f.parameter.Hints()
		hint := hints[f.hintIndex%len(hints)]
		f.hintIndex++
		m.acceptHint(hint)
		return nil
	}
	choices := f.choices()
	if len(choices) > 0 {
		if key == "left" || key == "right" || key == "space" || key == " " {
			index := slices.IndexFunc(choices, func(choice string) bool {
				return domain.EnumChoicesEqual(choice, f.editor.Value())
			})
			if key == "left" {
				index = (index + len(choices) - 1) % len(choices)
			} else {
				index = (index + 1) % len(choices)
			}
			f.editor.SetValue(choices[index])
			m.invalidatePreparation()
			m.resolve()
		}
		return nil
	}
	return m.editField(msg)
}

func (m *model) editField(msg tea.Msg) tea.Cmd {
	if m.cursor >= len(m.fields) {
		return nil
	}
	f := &m.fields[m.cursor]
	if _, ok := msg.(tea.PasteMsg); ok && !f.override {
		f.override = true
		f.editor.Focus()
	}
	if !f.override {
		return nil
	}
	before := f.editor.Value()
	var cmd tea.Cmd
	f.editor, cmd = f.editor.Update(msg)
	if before != f.editor.Value() {
		f.selectedHint = -1
		if f.parameter.Kind() == domain.StringKind && strings.TrimSpace(f.editor.Value()) != "" && len(fieldHints(*f)) > 0 {
			f.selectedHint = 0
		}
		m.invalidatePreparation()
		m.resolve()
	}
	return cmd
}

func fieldHints(f field) fuzzy.Matches {
	hints := f.parameter.Hints()
	if strings.TrimSpace(f.editor.Value()) == "" || f.parameter.Kind() == domain.StringListKind {
		matches := make(fuzzy.Matches, len(hints))
		for i, hint := range hints {
			matches[i] = fuzzy.Match{Str: hint, Index: i}
		}
		return matches
	}
	return find(strings.TrimSpace(f.editor.Value()), hints)
}

func (m *model) acceptHint(hint string) {
	f := &m.fields[m.cursor]
	if f.parameter.Kind() == domain.StringListKind {
		data, _ := json.Marshal([]string{hint})
		hint = string(data)
	}
	f.override = true
	f.editor.Focus()
	f.editor.SetValue(hint)
	f.selectedHint = -1
	m.invalidatePreparation()
	m.resolve()
}
