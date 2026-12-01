package tui

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// textEditor preserves input until shared argument resolution. Only the view escapes
// controls, since replacing a pasted newline can turn invalid JSON into valid JSON.
type textEditor struct {
	text        string
	cursor      int
	width       int
	focused     bool
	Placeholder string
}

func (e *textEditor) SetValue(value string) {
	e.text = value
	e.cursor = len(value)
}

func (e textEditor) Value() string       { return e.text }
func (e *textEditor) SetWidth(width int) { e.width = max(1, width) }
func (e *textEditor) Focus() tea.Cmd     { e.focused = true; return nil }
func (e *textEditor) Blur()              { e.focused = false }

func (e textEditor) Update(msg tea.Msg) (textEditor, tea.Cmd) {
	if !e.focused {
		return e, nil
	}
	switch msg := msg.(type) {
	case tea.PasteMsg:
		e.insert(msg.Content)
	case tea.KeyPressMsg:
		switch msg.String() {
		case "left", "ctrl+b":
			e.cursor = e.previous(e.cursor)
		case "right", "ctrl+f":
			e.cursor = e.next(e.cursor)
		case "home", "ctrl+a":
			e.cursor = 0
		case "end", "ctrl+e":
			e.cursor = len(e.text)
		case "backspace", "ctrl+h":
			start := e.previous(e.cursor)
			e.text = e.text[:start] + e.text[e.cursor:]
			e.cursor = start
		case "delete", "ctrl+d":
			e.text = e.text[:e.cursor] + e.text[e.next(e.cursor):]
		case "ctrl+u":
			e.text = e.text[e.cursor:]
			e.cursor = 0
		case "ctrl+k":
			e.text = e.text[:e.cursor]
		case "alt+b", "alt+left", "ctrl+left", "ctrl+w", "alt+backspace", "ctrl+backspace":
			end := e.cursor
			for e.cursor > 0 && e.space(e.previous(e.cursor)) {
				e.cursor = e.previous(e.cursor)
			}
			for e.cursor > 0 && !e.space(e.previous(e.cursor)) {
				e.cursor = e.previous(e.cursor)
			}
			if msg.String() == "ctrl+w" || msg.String() == "alt+backspace" || msg.String() == "ctrl+backspace" {
				e.text = e.text[:e.cursor] + e.text[end:]
			}
		case "alt+f", "alt+right", "ctrl+right", "alt+d", "alt+delete", "ctrl+delete":
			start := e.cursor
			for e.cursor < len(e.text) && e.space(e.cursor) {
				e.cursor = e.next(e.cursor)
			}
			for e.cursor < len(e.text) && !e.space(e.cursor) {
				e.cursor = e.next(e.cursor)
			}
			if msg.String() == "alt+d" || msg.String() == "alt+delete" || msg.String() == "ctrl+delete" {
				e.text = e.text[:start] + e.text[e.cursor:]
				e.cursor = start
			}

		default:
			if msg.Text != "" {
				e.insert(msg.Text)
			}
		}
	}
	return e, nil
}

func (e *textEditor) insert(text string) {
	e.text = e.text[:e.cursor] + text + e.text[e.cursor:]
	e.cursor += len(text)
}

func (e textEditor) previous(position int) int {
	if position == 0 {
		return 0
	}
	_, size := utf8.DecodeLastRuneInString(e.text[:position])
	return position - size
}

func (e textEditor) next(position int) int {
	if position == len(e.text) {
		return position
	}
	_, size := utf8.DecodeRuneInString(e.text[position:])
	return position + size
}

func (e textEditor) space(position int) bool {
	r, _ := utf8.DecodeRuneInString(e.text[position:])
	return unicode.IsSpace(r)
}

func displayRune(r rune) string {
	if unicode.IsControl(r) {
		quoted := strconv.QuoteRune(r)
		return quoted[1 : len(quoted)-1]
	}
	return string(r)
}

func (e textEditor) View() string {
	width := max(1, e.width)
	if e.text == "" && e.Placeholder != "" {
		placeholder := ansi.Truncate(e.Placeholder, width, "")
		if !e.focused || placeholder == "" {
			return placeholder
		}
		_, size := utf8.DecodeRuneInString(placeholder)
		return "\x1b[7m" + placeholder[:size] + "\x1b[0m" + placeholder[size:]
	}
	var tokens []string
	cursor := 0
	for offset, r := range e.text {
		if offset < e.cursor {
			cursor++
		}
		tokens = append(tokens, displayRune(r))
	}
	tokens = append(tokens, " ")
	start, used := cursor, ansi.StringWidth(tokens[cursor])
	for start > 0 && used+ansi.StringWidth(tokens[start-1]) <= width {
		start--
		used += ansi.StringWidth(tokens[start])
	}
	var view strings.Builder
	used = 0
	for i := start; i < len(tokens); i++ {
		token := tokens[i]
		if used+ansi.StringWidth(token) > width {
			if i == cursor {
				token = ansi.Truncate(token, width-used, "")
			} else {
				break
			}
		}
		if i == cursor && e.focused {
			view.WriteString("\x1b[7m")
		}
		view.WriteString(token)
		if i == cursor && e.focused {
			view.WriteString("\x1b[0m")
		}
		used += ansi.StringWidth(token)
	}
	return view.String()
}
