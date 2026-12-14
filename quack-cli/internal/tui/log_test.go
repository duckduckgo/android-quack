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

func TestLogReplaceRewrapsMiddleEntry(t *testing.T) {
	var log sessionLog
	log.resize(4, 6)
	log.add("a")
	step := log.add("bb")
	log.add("c")

	log.replace(step, "123456789")
	longer := log.view()
	log.replace(step, "x")
	shorter := log.view()

	assert.Equal(t, []string{"a", "1234", "5678", "9", "c", ""}, longer)
	assert.Equal(t, []string{"a", "x", "c", "", "", ""}, shorter)
}

func TestLogReplaceSplitsMultilineText(t *testing.T) {
	var log sessionLog
	log.resize(10, 5)
	log.add("a")
	step := log.add("bb")
	log.add("c")

	log.replace(step, "one\ntwo\nthree")
	multiline := log.view()
	log.replace(step, "done")
	single := log.view()

	assert.Equal(t, []string{"a", "one", "two", "three", "c"}, multiline)
	assert.Equal(t, []string{"a", "done", "c", "", ""}, single)
}

func TestLogReplaceKeepsLaterEntriesAddressable(t *testing.T) {
	var log sessionLog
	log.resize(10, 4)
	first := log.add("first")
	second := log.add("second")

	log.replace(first, "1\n2")
	log.replace(second, "two")

	assert.Equal(t, []string{"1", "2", "two", ""}, log.view())
}

func TestLogReplaceFollowsBottom(t *testing.T) {
	var log sessionLog
	log.resize(4, 2)
	log.add("a")
	step := log.add("bb")
	log.add("c")

	log.replace(step, "123456789")

	assert.Equal(t, []string{"9", "c"}, log.view())
}

func TestLogReplaceAboveScrolledViewKeepsVisibleRows(t *testing.T) {
	var log sessionLog
	log.resize(4, 2)
	log.add("a")
	step := log.add("bb")
	log.add("l1\nl2\nl3\nl4")
	log.scroll(2)
	require.Equal(t, []string{"l1", "l2"}, log.view())

	log.replace(step, "123456789")
	longer := log.view()
	log.replace(step, "x")
	shorter := log.view()

	assert.Equal(t, []string{"l1", "l2"}, longer)
	assert.Equal(t, []string{"l1", "l2"}, shorter)
}

func TestLogReplaceInsideScrolledViewKeepsTopRow(t *testing.T) {
	var log sessionLog
	log.resize(4, 3)
	log.add("a")
	step := log.add("bb")
	log.add("b\nc\nd")
	log.scroll(2)
	require.Equal(t, []string{"a", "bb", "b"}, log.view())

	log.replace(step, "123456789")

	assert.Equal(t, []string{"a", "1234", "5678"}, log.view())
}

func TestLogReplaceBelowScrolledViewKeepsTopRow(t *testing.T) {
	var log sessionLog
	log.resize(4, 2)
	log.add("a\nb\nc")
	step := log.add("bb")
	log.add("d")
	log.scroll(3)
	require.Equal(t, []string{"a", "b"}, log.view())

	log.replace(step, "123456789")
	longer := log.view()
	log.replace(step, "x")
	shorter := log.view()

	assert.Equal(t, []string{"a", "b"}, longer)
	assert.Equal(t, []string{"a", "b"}, shorter)
}

func TestLogReplaceClearsOverlappingSelection(t *testing.T) {
	var log sessionLog
	log.resize(4, 6)
	log.add("a")
	step := log.add("bb")
	log.add("c")
	log.marked = &span{from: point{row: 1, col: 0}, to: point{row: 2, col: 0}}

	log.replace(step, "123456789")

	assert.Nil(t, log.marked)
}

func TestLogReplaceKeepsSelectionAbove(t *testing.T) {
	var log sessionLog
	log.resize(4, 6)
	log.add("a")
	step := log.add("bb")
	log.marked = &span{from: point{row: 0, col: 0}, to: point{row: 0, col: 0}}

	log.replace(step, "123456789")

	require.NotNil(t, log.marked)
	assert.Equal(t, "a", log.markedText())
}

func TestLogReplaceMovesSelectionBelow(t *testing.T) {
	var log sessionLog
	log.resize(4, 6)
	step := log.add("bb")
	log.add("cd")
	log.marked = &span{from: point{row: 1, col: 0}, to: point{row: 1, col: 1}}

	log.replace(step, "123456789")

	require.NotNil(t, log.marked)
	assert.Equal(t, "cd", log.markedText())
}

func TestLogReplaceIgnoresEvictedEntries(t *testing.T) {
	var log sessionLog
	log.resize(20, 2)
	evicted := log.add("first")
	log.add(strings.Repeat("x\n", 9_999) + "last")
	partial := log.add(strings.Repeat("y\n", 10_000) + "end")
	before := log.view()

	replacedEvicted := log.replace(evicted, "changed")
	replacedPartial := log.replace(partial, "changed")

	assert.False(t, replacedEvicted)
	assert.False(t, replacedPartial)
	assert.Equal(t, before, log.view())
	assert.Equal(t, []string{"y", "end"}, log.view())
}

func TestLogReplaceIgnoresEntriesFromBeforeClear(t *testing.T) {
	var log sessionLog
	log.resize(20, 2)
	old := log.add("old")
	log.clear()
	log.add("new")

	replaced := log.replace(old, "changed")

	assert.False(t, replaced)
	assert.Equal(t, []string{"new", ""}, log.view())
}

func TestLogReplaceGrowthEnforcesLineLimit(t *testing.T) {
	var log sessionLog
	log.resize(20, 2)
	log.add("oldest")
	step := log.add("step")
	log.add("newest")

	log.replace(step, strings.Repeat("r\n", 9_998)+"r")
	newest := log.view()
	log.scroll(20_000)
	oldest := log.view()

	assert.Equal(t, []string{"r", "newest"}, newest)
	assert.Equal(t, []string{"r", "r"}, oldest)
}

func TestLogReplaceKeepsByteLimitExact(t *testing.T) {
	var log sessionLog
	log.resize(20, 2)
	log.add("keep")
	step := log.add("step")
	log.replace(step, "a much longer step\nwith two lines")
	log.replace(step, "s")
	// "keep\ns\n" plus the filler reaches the cap exactly.
	log.add(strings.Repeat("x", maxLogBytes-len("keep\ns\n")))
	log.scroll(maxLogBytes)
	full := log.view()

	log.add("")
	log.scroll(maxLogBytes)
	over := log.view()

	assert.Equal(t, []string{"keep", "s"}, full)
	assert.Equal(t, "s", over[0])
}

func TestLogReplaceGrowthEnforcesByteLimit(t *testing.T) {
	var log sessionLog
	log.resize(20, 2)
	log.add(strings.Repeat("x", maxLogBytes-len("\nstep")))
	step := log.add("step")

	log.replace(step, "steps")
	log.scroll(20_000)

	assert.Equal(t, []string{"steps", ""}, log.view())
}

func TestLogReplaceWithIdenticalTextChangesNothing(t *testing.T) {
	var log sessionLog
	log.resize(4, 2)
	log.add("a")
	step := log.add("one\ntwo")
	log.add("b\nc")
	log.scroll(1)
	log.marked = &span{from: point{row: 1, col: 0}, to: point{row: 2, col: 2}}
	before := log.view()

	replaced := log.replace(step, "one\ntwo")

	assert.True(t, replaced)
	assert.Equal(t, before, log.view())
	require.NotNil(t, log.marked)
	assert.Equal(t, "one\ntwo", log.markedText())
}

func TestLogReplaceBeforeFirstResize(t *testing.T) {
	var log sessionLog
	log.add("a")
	step := log.add("bb")
	log.add("c")

	log.replace(step, "123456789")
	log.resize(4, 5)

	assert.Equal(t, []string{"a", "1234", "5678", "9", "c"}, log.view())
}

func TestLogReplaceThatOverflowsKeepsNewestLines(t *testing.T) {
	var log sessionLog
	log.resize(20, 2)
	log.add("oldest")
	step := log.add("step")
	log.add("newest")

	log.replace(step, "dropped\n"+strings.Repeat("r\n", 9_999))
	log.replace(step, "ignored")
	newest := log.view()
	log.scroll(20_000)
	oldest := log.view()

	assert.Equal(t, []string{"", "newest"}, newest)
	assert.Equal(t, []string{"r", "r"}, oldest)
}
