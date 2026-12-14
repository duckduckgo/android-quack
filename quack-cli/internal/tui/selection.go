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

// moveSelectionRows forgets selection and mouse state on rows from start up to end, which changed,
// and moves state on later rows by delta.
func (l *sessionLog) moveSelectionRows(start int, end int, delta int) {
	move := func(row *int) bool {
		switch {
		case *row < start:
			return true
		case *row < end:
			return false
		}
		*row += delta
		return true
	}
	if l.marked != nil && l.marked.to.row >= start {
		if l.marked.from.row < end {
			l.marked = nil
		} else {
			move(&l.marked.from.row)
			move(&l.marked.to.row)
		}
	}
	if l.mouse.dragging {
		l.mouse.dragging = move(&l.mouse.anchor.row)
	}
	if !l.mouse.pressedAt.IsZero() && !move(&l.mouse.pressed.row) {
		l.mouse.pressedAt = time.Time{}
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
