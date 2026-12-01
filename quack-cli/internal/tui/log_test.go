package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogRewrapKeepsScrolledWideCharactersVisible(t *testing.T) {
	var log sessionLog
	log.resize(5, 2)
	log.add("甲乙丙丁戊己庚辛壬癸乾坤天地主宰")
	log.scroll(2)
	require.Equal(t, []string{"壬癸", "乾坤"}, log.view())

	log.resize(4, 3)

	assert.Equal(t, []string{"壬癸", "乾坤", "天地"}, log.view())
}

func TestLogAppendsKeepScrolledTextVisible(t *testing.T) {
	var log sessionLog
	log.resize(20, 2)
	log.add("one\ntwo\nthree\nfour")
	log.scroll(1)

	log.add("five\nsix")

	assert.Equal(t, []string{"two", "three"}, log.view())
}

func TestLogLineLimitKeepsNewestCompleteLines(t *testing.T) {
	var log sessionLog
	log.resize(20, 2)
	log.add("discard me")

	log.add(strings.Repeat("retained\n", 9_999) + "newest")
	log.scroll(20_000)
	oldest := log.view()
	log.scroll(-20_000)
	newest := log.view()

	assert.Equal(t, []string{"retained", "retained"}, oldest)
	assert.Equal(t, []string{"retained", "newest"}, newest)
}

func TestLogByteLimitCountsANSIUnicodeAndSeparators(t *testing.T) {
	var log sessionLog
	const styled = "\x1b[31m🦆界\x1b[0m"
	log.add(strings.Repeat("x", (10<<20)-1-len(styled)))
	log.add(styled)

	log.add("")
	log.resize(40, 2)
	view := log.view()

	require.Len(t, view, 2)
	assert.Equal(t, "🦆界", ansi.Strip(view[0]))
	assert.Equal(t, "", view[1])
	log.scroll(20_000)
	assert.Equal(t, view, log.view())
}

func TestOversizedLogLineKeepsNoticeAndFollowingText(t *testing.T) {
	var log sessionLog
	log.resize(40, 4)
	log.add("history")
	huge := strings.Repeat("🦆", (10<<20)/4+1)

	log.add("older\n" + huge + "\n🦆 newest\n")

	assert.Equal(t, []string{"[log line exceeded 10 MiB]", "🦆 newest", "", ""}, log.view())
}

func TestLogCopyJoinsSoftWrapsAndPreservesRealNewlines(t *testing.T) {
	var log sessionLog
	log.resize(6, 4)
	log.add("\x1b[31malpha beta\x1b[0m\ngamma")
	log.marked = &span{from: point{row: 0, col: 2}, to: point{row: 2, col: 2}}

	copied := log.markedText()

	assert.Equal(t, "pha beta\ngam", copied)
}

func TestLogDoubleClickWordUsesTerminalCells(t *testing.T) {
	var log sessionLog
	log.resize(20, 2)
	log.add("  界🦆 word  ")

	selected, ok := log.word(point{row: 0, col: 9})

	require.True(t, ok)
	log.marked = &selected
	assert.Equal(t, "word", log.markedText())
}

func TestLogClearKeepsViewportDimensions(t *testing.T) {
	var log sessionLog
	log.resize(3, 2)
	log.add("old text")

	log.clear()
	cleared := log.view()
	log.add("new text")
	appended := log.view()

	assert.Equal(t, []string{"", ""}, cleared)
	assert.Equal(t, []string{" te", "xt"}, appended)
}
