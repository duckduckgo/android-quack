package tui

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// point locates a terminal cell within a wrapped log row.
type point struct {
	row int
	col int
}

// span selects inclusive endpoints in display order.
type span struct {
	from point
	to   point
}

type mouse struct {
	dragging  bool
	anchor    point
	pressed   point
	pressedAt time.Time
}

func (l *sessionLog) discardSelectionRows(n int) {
	if l.marked != nil {
		l.marked.from.row -= n
		l.marked.to.row -= n
		if l.marked.from.row < 0 {
			l.marked = nil
		}
	}
	if l.mouse.dragging {
		l.mouse.anchor.row -= n
		l.mouse.dragging = l.mouse.anchor.row >= 0
	}
	if !l.mouse.pressedAt.IsZero() {
		l.mouse.pressed.row -= n
		if l.mouse.pressed.row < 0 {
			l.mouse.pressedAt = time.Time{}
		}
	}
}

func (l *sessionLog) at(x int, y int) point {
	row := l.top() + y
	switch {
	case len(l.rows) == 0 || row < 0:
		return point{}
	case row >= len(l.rows):
		return point{len(l.rows) - 1, l.width}
	}
	return point{row, max(0, x)}
}

func (l *sessionLog) word(at point) (span, bool) {
	plain := ansi.Strip(l.rows[at.row].text)
	letter := func(col int) bool {
		cell := ansi.Cut(plain, col, col+1)
		return cell != "" && strings.TrimSpace(cell) != ""
	}
	if !letter(at.col) {
		return span{}, false
	}
	from, to := at.col, at.col
	for from > 0 && letter(from-1) {
		from--
	}
	for letter(to + 1) {
		to++
	}
	return span{point{at.row, from}, point{at.row, to}}, true
}

func (l *sessionLog) markedText() string {
	var b strings.Builder
	for row := l.marked.from.row; row <= l.marked.to.row; row++ {
		from, to := l.markedCols(row)
		text := ansi.Cut(ansi.Strip(l.rows[row].text), from, to)
		if row < l.marked.to.row && l.rows[row+1].continues {
			b.WriteString(text)
			continue
		}
		b.WriteString(strings.TrimRight(text, " "))
		if row < l.marked.to.row {
			b.WriteString("\n")
		}
	}
	return b.String()
}

func (l *sessionLog) markedCols(row int) (from, to int) {
	from, to = 0, l.width
	if row == l.marked.from.row {
		from = l.marked.from.col
	}
	if row == l.marked.to.row {
		to = l.marked.to.col + 1
	}
	return from, to
}

func (l *sessionLog) highlight(row int) string {
	text := l.rows[row].text
	if l.marked == nil || row < l.marked.from.row || row > l.marked.to.row {
		return text
	}
	plain := ansi.Strip(text)
	from, to := l.markedCols(row)
	to = min(to, ansi.StringWidth(plain))
	if from >= to {
		return plain
	}
	return ansi.Cut(plain, 0, from) + markedStyle.Render(ansi.Cut(plain, from, to)) + ansi.Cut(plain, to, l.width)
}

func earlier(a point, b point) point {
	if b.row < a.row || b.row == a.row && b.col < a.col {
		return b
	}
	return a
}

func later(a point, b point) point {
	if earlier(a, b) == a {
		return b
	}
	return a
}

var markedStyle = lipgloss.NewStyle().Reverse(true)

const doubleClickTime = 500 * time.Millisecond
