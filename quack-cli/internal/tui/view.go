package tui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
)

const (
	panelRows   = 6
	maxListRows = 10
)

var (
	selectedStyle = lipgloss.NewStyle().Bold(true)
	statusStyle   = lipgloss.NewStyle().Faint(true)
	ruleStyle     = lipgloss.NewStyle().Faint(true)
	problemStyle  = lipgloss.NewStyle().Foreground(lipgloss.Red)
	promptStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Cyan)
	matchStyle    = lipgloss.NewStyle().Foreground(lipgloss.Cyan)
)

func (m *model) View() tea.View {
	view := tea.NewView(strings.Join(m.screenRows(), "\n"))
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	return view
}

func (m *model) logHeight() int { return max(0, m.height-panelRows) }

func (m *model) logShown() int { return min(m.logHeight(), m.logHeight()+1-len(m.overlay())) }

func (m *model) screenRows() []string {
	rows := m.log.view()
	if m.width < 24 || m.height < 8 {
		return fit(append(rows, "Make the window larger."), m.width, m.height)
	}
	rule := ruleStyle.Render(strings.Repeat("─", m.width))
	rows = append(rows, "", m.title())
	if overlay := m.overlay(); len(overlay) > 0 {
		copy(rows[len(rows)-len(overlay)-1:], append([]string{rule}, overlay...))
	}
	rows = append(rows, rule, m.inputRow(), rule, statusStyle.Render(" "+m.footer()))
	return fit(rows, m.width, m.height)
}

func fit(lines []string, width int, height int) []string {
	height = max(0, height)
	lines = append(lines, make([]string, max(0, height-len(lines)))...)[:height]
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, max(0, width), "…")
	}
	return lines
}

func (m *model) title() string {
	title := selectedStyle.Render("quack")
	if m.target != (domain.Target{}) {
		app := m.target.Package
		if m.appVersion != "" {
			app += " " + visibleText(m.appVersion)
		}
		return title + statusStyle.Render(" · "+app+" · "+m.target.Serial)
	}
	status := "no device"
	if m.busy {
		status = "looking for devices…"
	} else if m.pickerDevice != "" {
		status = m.pickerDevice + " · pick an app"
	} else if len(m.devices) > 0 {
		status = fmt.Sprintf("%d devices · /device to pick one", len(m.devices))
	}
	return title + statusStyle.Render(" · "+status)
}

func (m *model) overlay() []string {
	limit := min(maxListRows, m.logHeight()+1)
	if m.screen == formScreen && !m.palette {
		return m.formRows(limit)
	}
	if m.screen == targetsScreen && !m.palette {
		return m.pickerView(limit)
	}
	if !m.promptOpen() {
		return nil
	}
	choices, _ := m.choices()
	if len(choices) == 0 {
		return []string{statusStyle.Render("  no match")}
	}
	count := min(limit, len(choices))
	selected := min(m.cursor, len(choices)-1)
	first := max(0, selected-count+1)
	idWidth := 0
	for _, c := range choices {
		idWidth = max(idWidth, ansi.StringWidth(c.id+c.suffix()))
	}
	var rows []string
	for i := first; i < first+count; i++ {
		c := choices[i]
		marker, style := "  ", lipgloss.NewStyle()
		if i == selected {
			marker, style = selectedStyle.Render("▸ "), selectedStyle
		}
		padding := strings.Repeat(" ", idWidth-ansi.StringWidth(c.id+c.suffix())+3)
		rows = append(
			rows,
			marker+highlight(c.id, c.matched, style)+statusStyle.Render(c.suffix())+padding+statusStyle.Render(firstLine(c.description)),
		)
	}
	slices.Reverse(rows)
	return rows
}

func (c choice) suffix() string {
	if c.command || c.group {
		return ""
	}
	return capabilityMarker(c.capability.ID().Kind())
}

func capabilityMarker(kind domain.CapabilityKind) string {
	if kind == domain.RecipeKind {
		return " ƒ"
	}
	return ""
}

func highlight(id string, matched []int, style lipgloss.Style) string {
	var b strings.Builder
	for i, r := range id {
		s := style
		if slices.Contains(matched, i) {
			s = s.Inherit(matchStyle)
		}
		b.WriteString(s.Render(visibleText(string(r))))
	}
	return b.String()
}

func firstLine(text string) string { line, _, _ := strings.Cut(text, "\n"); return line }

func (m *model) inputRow() string {
	if m.screen == formScreen && !m.palette {
		return "› " + m.commandLine()
	}
	choices, total := m.choices()
	counter := fmt.Sprintf("%d/%d", len(choices), total)
	if m.screen == targetsScreen && !m.palette {
		rows, all := m.pickerRows()
		counter = fmt.Sprintf("%d/%d", len(rows), all)
	}
	if m.browsing && m.group != "" {
		counter = m.group + " " + counter
	}
	counter = statusStyle.Render(counter)
	line := ansi.Truncate(m.query.View(), max(1, m.width-ansi.StringWidth(counter)-1), "")
	return line + strings.Repeat(" ", max(1, m.width-ansi.StringWidth(line)-ansi.StringWidth(counter))) + counter
}

func (m *model) footer() string {
	if m.notice != "" {
		return m.notice
	}
	if m.busy {
		if m.running() {
			return strings.TrimSpace(m.spinner.View()) + " " + m.capability.ID().Name() + capabilityMarker(m.capability.ID().Kind()) +
				" · ctrl+c cancel"

		}
		return "loading… · ctrl+c cancel/quit"
	}
	if m.screen == formScreen && !m.palette {
		if m.message != "" {
			return m.message
		}
		if m.cursor < len(m.fields) {
			f := m.fields[m.cursor]
			if len(f.parameter.Hints()) > 0 {
				if f.selectedHint >= 0 {
					return "enter pick/next · ↑↓ select · esc deselect"
				}
				return "↑ hints · enter next/run · tab next · shift+tab back · esc close"
			}
			if len(f.choices()) > 0 {
				return "←→ choose · enter next/run · tab next · shift+tab back · ctrl+o fallback · esc close"
			}
		}
		return "enter next/run · ↑↓ field · tab next · shift+tab back · ctrl+o fallback · esc close"
	}
	if m.screen == targetsScreen && !m.palette {
		return "enter choose · ↑↓ select · esc back · ctrl+c cancel/quit"
	}
	prefix := ""
	if m.log.scrolled > 0 {
		prefix = "scrolled back · end newest · "
	}
	if m.promptOpen() {
		choices, _ := m.choices()
		if m.cursor < len(choices) && choices[m.cursor].group {
			return prefix + "enter or → open · ↑↓ select · esc close · ctrl+c cancel/quit"
		}
		if m.browsing && m.group != "" {
			return prefix + "enter run · tab params · ↑↓ select · ← back · esc close · ctrl+c cancel/quit"
		}
		return prefix + "enter run · tab params · ↑↓ select · esc close · ctrl+c cancel/quit"
	}
	return prefix + "type to search · ↑ browse · ctrl+o open app · ctrl+c cancel/quit"
}

func (m *model) fieldWidth() int { return min(max(m.width/3, 10), 40) }

func (m *model) formRows(limit int) []string {
	heading := selectedStyle.Render(m.capability.ID().Name()) + statusStyle.Render(capabilityMarker(m.capability.ID().Kind()))
	if description := firstLine(m.capability.Description()); description != "" {
		heading += statusStyle.Render(" · " + description)
	}
	rows := []string{heading}
	names := 0
	for _, f := range m.fields {
		names = max(names, ansi.StringWidth(f.parameter.Name()))
	}

	if m.cursor < len(m.fields) && len(m.fields[m.cursor].parameter.Hints()) > 0 && limit >= 2 {
		f := m.fields[m.cursor]
		hints := fieldHints(f)
		count := min(len(hints), max(0, limit-2))
		first := max(0, f.selectedHint-count+1)
		var hintRows []string
		for i := first; i < first+count; i++ {
			marker, style := "  ", lipgloss.NewStyle()
			if i == f.selectedHint {
				marker, style = selectedStyle.Render("▸ "), selectedStyle
			}
			hintRows = append(hintRows, strings.Repeat(" ", names+2)+marker+highlight(hints[i].Str, hints[i].MatchedIndexes, style))
		}
		slices.Reverse(hintRows)
		rows = append(rows, hintRows...)
		rows = append(rows, m.fieldRow(m.cursor, names))
		return rows
	}
	count := min(len(m.fields), max(0, limit-1))
	first := max(0, min(m.cursor, len(m.fields)-1)-count+1)
	for i := first; i < first+count; i++ {
		rows = append(rows, m.fieldRow(i, names))
	}
	if len(m.fields) == 0 {
		rows = append(rows, "  enter run")
	}
	return rows[:min(limit, len(rows))]
}

func (m *model) fieldRow(index int, names int) string {
	f := m.fields[index]
	editor := f.editor
	if !f.override {
		editor.SetValue("")
		editor.Placeholder = string(f.parameter.Kind())
		if argument, ok := m.resolved[f.parameter.Name()]; ok {
			editor.Placeholder = string(argument.Source) + ": " + displayArgument(argument)
		}
	}
	text := editor.View()
	if f.override && len(f.choices()) > 0 {
		text = choiceText(f, m.fieldWidth())
	}
	note := visibleText(firstLine(f.parameter.Description()))

	marker := "  "
	if index == m.cursor {
		marker = selectedStyle.Render("▸ ")
	}
	text = ansi.Truncate(text, m.fieldWidth(), "…")
	return marker + f.parameter.Name() + strings.Repeat(
		" ",
		names-ansi.StringWidth(f.parameter.Name())+2,
	) + text + strings.Repeat(
		" ",
		max(2, m.fieldWidth()-ansi.StringWidth(text)+2),
	) + statusStyle.Render(
		note,
	)
}

func choiceText(f field, width int) string {
	choices := f.choices()
	labels := make([]string, len(choices))
	widths := make([]int, len(choices))
	// Account for the spaces between choices and the two selection markers.
	textWidth := len(choices) + 1
	selected := -1
	for i, value := range choices {
		labels[i] = visibleText(value)
		if labels[i] == "" {
			labels[i] = `""`
		}
		widths[i] = ansi.StringWidth(labels[i])
		textWidth += widths[i]
		if domain.EnumChoicesEqual(value, f.editor.Value()) {
			selected = i
		}
	}
	if selected < 0 {
		return strings.Join(labels, " ")
	}
	first, end := 0, len(labels)
	for {
		omittedWidth := 0
		if first > 0 {
			omittedWidth += 2
		}
		if end < len(labels) {
			omittedWidth += 2
		}
		if end-first == 1 || textWidth+omittedWidth <= width {
			break
		}
		if selected-first > end-selected-1 {
			textWidth -= widths[first] + 1
			first++
		} else {
			end--
			textWidth -= widths[end] + 1
		}
	}
	prefix, suffix := "", ""
	if first > 0 {
		prefix = "… "
	}
	if end < len(labels) {
		suffix = " …"
	}
	label := labels[selected]
	if end-first == 1 {
		label = ansi.Truncate(label, width-ansi.StringWidth(prefix+suffix)-2, "…")
	}
	labels[selected] = selectedStyle.Render("‹" + label + "›")
	return prefix + strings.Join(labels[first:end], " ") + suffix
}

func (m *model) commandLine() string {
	line := "run " + m.capability.ID().Name() + " --kind " + string(m.capability.ID().Kind())
	for _, f := range m.fields {
		if f.override {
			value := visibleText(f.editor.Value())
			if argument, ok := m.resolved[f.parameter.Name()]; ok && argument.EnvironmentDerived {
				value = "********"
			}
			line += " " + f.parameter.Name() + "=" + strconv.Quote(value)
		}
	}
	return line
}

type pickRow struct {
	label   string
	matched []int
	note    string
	serial  string
	pkg     string
	ready   bool
}

func (m *model) pickerRows() ([]pickRow, int) {
	var all []pickRow
	serial, pkg := m.options.Serial, m.options.Package
	if serial == "" {
		serial = m.app.DeviceFallback.Serial
	}
	if m.manualPicker {
		serial, pkg = "", ""
	}
	for _, device := range m.devices {
		if serial != "" && device.Serial != serial {
			continue
		}
		if m.pickerDevice != "" {
			if device.Serial != m.pickerDevice {
				continue
			}
			for _, packageName := range device.Packages {
				if pkg != "" && packageName != pkg {
					continue
				}
				all = append(
					all,
					pickRow{label: packageName, serial: device.Serial, pkg: packageName, ready: device.State == domain.DeviceReady},
				)
			}
			continue
		}
		packages := slices.DeleteFunc(slices.Clone(device.Packages), func(name string) bool { return pkg != "" && pkg != name })
		row := pickRow{label: device.Serial, serial: device.Serial, ready: device.State == domain.DeviceReady && len(packages) > 0}
		if device.Model != "" {
			row.label = device.Model + " · " + device.Serial
		}
		if device.Problem != "" {
			row.note = "query failed"
		} else if device.State != domain.DeviceReady {
			row.note = string(device.State)
		} else if len(packages) == 0 {
			row.note = "no quack-enabled app"
		} else if len(packages) == 1 {
			row.note = "1 app"
		} else {
			row.note = fmt.Sprintf("%d apps", len(packages))
		}
		all = append(all, row)
	}
	total := len(all)
	if m.query.Value() == "" {
		return all, total
	}
	labels := make([]string, len(all))
	for i, row := range all {
		labels[i] = row.label
	}
	var rows []pickRow
	for _, match := range find(m.query.Value(), labels) {
		row := all[match.Index]
		row.matched = match.MatchedIndexes
		rows = append(rows, row)
	}
	return rows, total
}

func (m *model) pickerKey(msg tea.KeyPressMsg) tea.Cmd {
	rows, _ := m.pickerRows()
	switch msg.String() {
	case "esc":
		if m.pickerDevice != "" {
			m.pickerDevice = ""
			m.query.Placeholder = "pick a device"
		} else if m.target != (domain.Target{}) && !m.targetUnavailable {
			m.screen = browseScreen
			m.query.Placeholder = "search actions and recipes, / for commands"
		}

		m.clearPrompt()
		return nil
	case "up", "ctrl+p", "down", "ctrl+n":
		direction := 1
		if msg.String() == "down" || msg.String() == "ctrl+n" {
			direction = -1
		}
		for i := m.cursor + direction; i >= 0 && i < len(rows); i += direction {
			if rows[i].ready {
				m.cursor = i
				break
			}
		}
		return nil
	case "enter":
		if m.busy || m.cursor >= len(rows) || !rows[m.cursor].ready {
			return nil
		}
		row := rows[m.cursor]
		if row.pkg != "" {
			return m.describe(domain.Target{Serial: row.serial, Package: row.pkg})
		}
		m.pickerDevice = row.serial
		m.clearPrompt()
		m.query.Placeholder = "pick an app"
		packages, _ := m.pickerRows()
		if len(packages) == 1 && packages[0].ready {
			return m.describe(domain.Target{Serial: packages[0].serial, Package: packages[0].pkg})
		}
		return nil
	}
	before := m.query.Value()
	var cmd tea.Cmd
	m.query, cmd = m.query.Update(msg)
	if before != m.query.Value() {
		m.cursor = 0
	}
	if strings.HasPrefix(m.query.Value(), "/") {
		m.palette = true
	}
	return cmd
}

func (m *model) pickerView(limit int) []string {
	rows, _ := m.pickerRows()
	if len(rows) == 0 {
		text := "no device"
		if m.busy {
			text = "looking for devices…"
		} else if m.pickerDevice != "" {
			text = "no quack-enabled app"
		}
		return []string{statusStyle.Render("  " + text)}
	}
	selected := min(m.cursor, len(rows)-1)
	count := min(limit, len(rows))
	first := max(0, selected-count+1)
	width := 0
	for _, row := range rows {
		width = max(width, ansi.StringWidth(row.label))
	}
	var lines []string
	for i := first; i < first+count; i++ {
		row := rows[i]
		marker, style := "  ", lipgloss.NewStyle()
		if selected == i && row.ready {
			marker, style = selectedStyle.Render("▸ "), selectedStyle
		}
		lines = append(
			lines,
			marker+highlight(
				row.label,
				row.matched,
				style,
			)+strings.Repeat(
				" ",
				width-ansi.StringWidth(row.label)+3,
			)+statusStyle.Render(
				row.note,
			),
		)
	}
	slices.Reverse(lines)
	return lines
}

func (m *model) click(msg tea.MouseClickMsg) tea.Cmd {
	l := &m.log
	l.marked = nil
	l.mouse.dragging = false
	if msg.Button != tea.MouseLeft || msg.Y < 0 || msg.Y >= m.logShown() || len(l.rows) == 0 {
		return nil
	}
	at := l.at(msg.X, msg.Y)
	now := time.Now()
	double := at == l.mouse.pressed && now.Sub(l.mouse.pressedAt) < doubleClickTime
	l.mouse.pressed, l.mouse.pressedAt = at, now
	if double {
		l.mouse.pressedAt = time.Time{}
		if word, ok := l.word(at); ok {
			l.marked = &word
			return m.copy(l.markedText())
		}
		return nil
	}
	l.mouse.dragging, l.mouse.anchor = true, at
	return nil
}

func (m *model) drag(msg tea.MouseMotionMsg) {
	l := &m.log
	if !l.mouse.dragging {
		return
	}
	shown := m.logShown()
	if msg.Y <= 0 {
		l.scroll(1)
	} else if msg.Y >= shown {
		l.scroll(-1)
	}
	at := l.at(msg.X, min(msg.Y, shown-1))
	if at == l.mouse.anchor {
		l.marked = nil
		return
	}
	l.marked = &span{from: earlier(l.mouse.anchor, at), to: later(l.mouse.anchor, at)}
}

func (m *model) release() tea.Cmd {
	l := &m.log
	if !l.mouse.dragging {
		return nil
	}
	l.mouse.dragging = false
	if l.marked == nil {
		return nil
	}
	return m.copy(l.markedText())
}

func (m *model) copy(text string) tea.Cmd {
	if text == "" {
		return nil
	}
	write := m.clipboard
	return tea.Batch(
		tea.SetClipboard(text),
		func() tea.Msg { _ = write(text); return nil },
		m.showNotice(fmt.Sprintf("copied %d characters", utf8.RuneCountInString(text))),
	)
}

func dataLines(data json.RawMessage) string {
	if data == nil {
		return ""
	}
	var b strings.Builder
	// JSON remains text here so long and floating-point tokens retain their spelling.
	for _, line := range strings.Split(string(data), "\n") {
		b.WriteString("\n  " + visibleText(line))
	}
	return b.String()
}

func (m *model) resizeQuery() {
	widest := len(strconv.Itoa(max(len(m.catalog.All()), len(commands))))
	width := m.width - ansi.StringWidth(m.query.Prompt) - 2*widest - 3
	if m.screen == targetsScreen {
		width = m.width - ansi.StringWidth(m.query.Prompt) - 9
	}
	m.query.SetWidth(max(1, width))
}

func (m *model) keepPickerSelection(selected pickRow) {
	rows, _ := m.pickerRows()
	m.cursor = 0
	firstReady := -1
	for i, row := range rows {
		if !row.ready {
			continue
		}
		if firstReady < 0 {
			firstReady = i
		}
		if selected.serial == row.serial && selected.pkg == row.pkg {
			m.cursor = i
			return
		}
	}
	if firstReady >= 0 {
		m.cursor = firstReady
	}
}
