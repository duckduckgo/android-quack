package tui

import (
	"bytes"
	"cmp"
	"io"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	maxLogLines   = 10_000
	maxLogBytes   = 10 << 20
	oversizedLine = "[log line exceeded 10 MiB]"
)

type sessionLog struct {
	lines          []logLine
	bytes          int // Original text, including ANSI and one LF between logical lines.
	width          int
	height         int
	rows           []logRow
	scrolled       int
	marked         *span
	mouse          mouse
	newestEntry    uint64
	evictedThrough uint64
}

type logEntry struct {
	id uint64
}

type logLine struct {
	text  string
	rows  int
	entry uint64
}

type logRow struct {
	text      string
	continues bool
}

func (l *sessionLog) add(text string) logEntry {
	l.newestEntry++
	entry := logEntry{l.newestEntry}
	lines, size, complete := newestLines(text)
	if len(l.lines) > 0 {
		size += l.bytes + 1
	}
	var dropped int
	for dropped < len(l.lines) && (!complete || len(l.lines)-dropped+len(lines) > maxLogLines || size > maxLogBytes) {
		size -= len(l.lines[dropped].text) + 1
		dropped++
	}
	l.dropFront(dropped)
	if !complete {
		l.evictedThrough = entry.id
	}

	before := len(l.rows)
	for i := range lines {
		lines[i].entry = entry.id
		lines[i].rows = l.wrapInto(&l.rows, lines[i].text)
	}
	l.lines = append(l.lines, lines...)
	l.bytes = size
	if l.scrolled > 0 {
		l.scroll(len(l.rows) - before)
	}
	return entry
}

func (l *sessionLog) replace(entry logEntry, text string) bool {
	if entry.id <= l.evictedThrough || entry.id > l.newestEntry {
		return false
	}
	i, _ := slices.BinarySearchFunc(l.lines, entry.id, func(line logLine, id uint64) int { return cmp.Compare(line.entry, id) })
	j := i
	oldRows, oldSize := 0, -1
	for j < len(l.lines) && l.lines[j].entry == entry.id {
		oldRows += l.lines[j].rows
		oldSize += len(l.lines[j].text) + 1
		j++
	}
	if i == j {
		return false
	}
	if sameText(l.lines[i:j], text) {
		return true
	}
	end := len(l.rows)
	for _, line := range l.lines[j:] {
		end -= line.rows
	}
	start := end - oldRows

	lines, size, complete := newestLines(text)
	var rows []logRow
	for k := range lines {
		lines[k].entry = entry.id
		lines[k].rows = l.wrapInto(&rows, lines[k].text)
	}
	delta := len(rows) - oldRows
	if l.scrolled > 0 && end > l.top() {
		// Hold the top row unless the change is above the view.
		l.scrolled += delta
	}
	if delta != 0 {
		l.moveSelectionRows(start, end, delta)
	}
	l.rows = slices.Replace(l.rows, start, end, rows...)
	l.lines = slices.Replace(l.lines, i, j, lines...)
	size += l.bytes - oldSize

	dropped := 0
	if !complete {
		dropped = i
		l.evictedThrough = entry.id
	}
	for _, line := range l.lines[:dropped] {
		size -= len(line.text) + 1
	}
	for dropped < len(l.lines) && (len(l.lines)-dropped > maxLogLines || size > maxLogBytes) {
		size -= len(l.lines[dropped].text) + 1
		dropped++
	}
	l.bytes = size
	l.dropFront(dropped)
	l.scroll(0)
	return true
}

func sameText(lines []logLine, text string) bool {
	for k, line := range lines {
		if k > 0 {
			if !strings.HasPrefix(text, "\n") {
				return false
			}
			text = text[1:]
		}
		if !strings.HasPrefix(text, line.text) {
			return false
		}
		text = text[len(line.text):]
	}
	return text == ""
}

func (l *sessionLog) dropFront(lines int) {
	if lines == 0 {
		return
	}
	l.evictedThrough = max(l.evictedThrough, l.lines[lines-1].entry)
	rows := 0
	for _, line := range l.lines[:lines] {
		rows += line.rows
	}
	clear(l.lines[:lines])
	l.lines = l.lines[lines:]
	clear(l.rows[:rows])
	l.rows = l.rows[rows:]
	if rows > 0 {
		l.moveSelectionRows(0, rows, -rows)
	}
}

// newestLines scans backward to allocate only the retained suffix. It returns the retained text
// size including separators, and whether all input lines fit. An oversized line evicts earlier
// history and becomes a notice if space remains. Lines remain whole so UTF-8 and ANSI sequences
// are never cut.
func newestLines(text string) ([]logLine, int, bool) {
	var lines []logLine
	size := 0
	complete := false
	for len(lines) < maxLogLines {
		i := strings.LastIndexByte(text, '\n')
		line := text[i+1:]
		oversized := len(line) > maxLogBytes
		if oversized {
			line = oversizedLine
		}
		if size+len(line) > maxLogBytes {
			break
		}
		// Each line owns its text even when a single line outlives a large batch.
		lines = append(lines, logLine{text: strings.Clone(line)})
		size += len(line) + 1
		if oversized || i < 0 {
			complete = !oversized
			break
		}
		text = text[:i]
	}
	slices.Reverse(lines)
	return lines, size - 1, complete // Only adjacent lines have a separator.
}

func (l *sessionLog) clear() {
	// Handles from before the clear must not reach new lines.
	*l = sessionLog{width: l.width, height: l.height, newestEntry: l.newestEntry, evictedThrough: l.newestEntry}
}

func (l *sessionLog) resize(width int, height int) {
	top := l.top()
	if width != l.width {
		oldRows := l.rows
		l.rows = nil
		l.width = width
		newTop := 0
		for i, line := range l.lines {
			start := len(l.rows)
			l.lines[i].rows = l.wrapInto(&l.rows, line.text)
			if l.scrolled > 0 && width > 0 && top >= 0 && top < line.rows {
				// Keep the cell at the old top in view. A wide character can
				// leave an unused cell at the right edge of a wrapped row.
				col := 0
				for _, row := range oldRows[:top] {
					col += ansi.StringWidth(row.text)
				}
				newTop = start
				for newTop < len(l.rows)-1 {
					n := ansi.StringWidth(l.rows[newTop].text)
					if col < n {
						break
					}
					col -= n
					newTop++
				}
			}
			oldRows = oldRows[line.rows:]
			top -= line.rows
		}
		top = newTop
		l.marked = nil
		l.mouse = mouse{}
	}
	if l.scrolled > 0 {
		l.scrolled = len(l.rows) - top - height
	}
	l.mouse.dragging = false
	l.height = height
	l.scroll(0)
}

func (l *sessionLog) scroll(rows int) {
	l.scrolled = max(0, min(l.scrolled+rows, len(l.rows)-l.height))
}

func (l *sessionLog) top() int {
	return max(0, len(l.rows)-l.scrolled-l.height)
}

func (l *sessionLog) view() []string {
	view := make([]string, max(0, l.height))
	top := l.top()
	for y := range view {
		if i := top + y; i < len(l.rows) {
			view[y] = l.highlight(i)
		}
	}
	return view
}

func (l *sessionLog) wrapInto(rows *[]logRow, line string) int {
	if l.width <= 0 {
		return 0
	}
	start := len(*rows)
	for text := range strings.SplitSeq(restyle(ansi.Hardwrap(line, l.width, true)), "\n") {
		*rows = append(*rows, logRow{text, len(*rows) > start})
	}
	return len(*rows) - start
}

func restyle(text string) string {
	var b bytes.Buffer
	w := lipgloss.NewWrapWriter(&b)
	// Writes to a bytes.Buffer cannot fail.
	_, _ = io.WriteString(w, text)
	w.Close()
	return b.String()
}
