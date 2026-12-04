package tui

import (
	"bytes"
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
	lines    []logLine
	bytes    int // Original text, including ANSI and one LF between logical lines.
	width    int
	height   int
	rows     []logRow
	scrolled int
	marked   *span
	mouse    mouse
}

type logLine struct {
	text string
	rows int
}

type logRow struct {
	text      string
	continues bool
}

func (l *sessionLog) add(text string) {
	lines, size, complete := newestLines(text)
	if len(l.lines) > 0 {
		size += l.bytes + 1
	}
	var dropped, rows int
	for dropped < len(l.lines) && (!complete || len(l.lines)-dropped+len(lines) > maxLogLines || size > maxLogBytes) {
		line := l.lines[dropped]
		size -= len(line.text) + 1
		rows += line.rows
		dropped++
	}
	clear(l.lines[:dropped])
	l.lines = l.lines[dropped:]
	clear(l.rows[:rows])
	l.rows = l.rows[rows:]
	if rows > 0 {
		l.discardSelectionRows(rows)
	}

	before := len(l.rows)
	for i := range lines {
		lines[i].rows = l.wrap(lines[i].text)
	}
	l.lines = append(l.lines, lines...)
	l.bytes = size
	if l.scrolled > 0 {
		l.scroll(len(l.rows) - before)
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
	*l = sessionLog{width: l.width, height: l.height}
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
			l.lines[i].rows = l.wrap(line.text)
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

func (l *sessionLog) wrap(line string) int {
	if l.width <= 0 {
		return 0
	}
	start := len(l.rows)
	for text := range strings.SplitSeq(restyle(ansi.Hardwrap(line, l.width, true)), "\n") {
		l.rows = append(l.rows, logRow{text, len(l.rows) > start})
	}
	return len(l.rows) - start
}

func restyle(text string) string {
	var b bytes.Buffer
	w := lipgloss.NewWrapWriter(&b)
	// Writes to a bytes.Buffer cannot fail.
	_, _ = io.WriteString(w, text)
	w.Close()
	return b.String()
}
