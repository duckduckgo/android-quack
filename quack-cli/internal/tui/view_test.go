package tui

import (
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCapabilitySearchHighlightsMatchedCharacters(t *testing.T) {
	m := sampleBrowser(t)

	m.Update(tea.KeyPressMsg{Code: 'a', Text: "acw"})
	rows := m.overlay()

	require.Len(t, rows, 1)
	assert.Equal(t, "acw", coloredText(rows[0]))
}

func TestTargetSearchHighlightsMatchedCharacters(t *testing.T) {
	cases := []struct {
		name     string
		device   string
		query    string
		expected string
	}{
		{name: "device", query: "P8", expected: "P8"},
		{name: "app", device: "emulator-5554", query: "dq", expected: "dq"},
		{name: "multiple words", query: "Pixel 8", expected: "Pixel8"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			m := sampleBrowser(t)
			m.screen = targetsScreen
			m.pickerDevice = test.device

			m.Update(tea.KeyPressMsg{Code: rune(test.query[0]), Text: test.query})
			rows := m.overlay()

			require.Len(t, rows, 1)
			assert.Equal(t, test.expected, coloredText(rows[0]))
		})
	}
}

func TestHintSearchHighlightsMatchedCharacters(t *testing.T) {
	m := browser(
		t,
		capability(t, domain.ActionKind, domain.ParameterSpec{Name: "region", Kind: domain.StringKind, Hints: []string{"Europe"}}),
		nil,
	)

	m.Update(tea.KeyPressMsg{Code: 'e', Text: "Er"})
	rows := m.overlay()

	require.Len(t, rows, 3)
	assert.Equal(t, "        ▸ Europe", ansi.Strip(rows[1]))
	assert.Equal(t, "Er", coloredText(rows[1]))
}

func TestEnumSelectionStaysVisibleWhenChoicesExceedFieldWidth(t *testing.T) {
	value := capability(
		t,
		domain.ActionKind,
		domain.ParameterSpec{Name: "label", Kind: domain.StringKind, Required: true},
		domain.ParameterSpec{Name: "environment", Kind: domain.EnumKind, Required: true,
			Choices: []string{"development", "staging", "verification", "production"}},
	)
	m := browser(t, value, nil)
	m.Update(tea.PasteMsg{Content: strings.Repeat("a", 80)})
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	expected := []string{
		"▸ environment  ‹development› staging …",
		"▸ environment  development ‹staging› …",
		"▸ environment  … staging ‹verification› …",
		"▸ environment  … ‹production›",
		"▸ environment  ‹development› staging …",
	}
	for _, row := range expected {
		content := ansi.Strip(m.View().Content)
		var selectedRow string
		for _, line := range strings.Split(content, "\n") {
			if strings.HasPrefix(line, "▸ environment") {
				selectedRow = strings.TrimRight(line, " ")
			}
		}

		assert.Equal(t, row, selectedRow)
		m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	}
}

func TestLongEnumSelectionRetainsBothSelectionMarkers(t *testing.T) {
	value := capability(t, domain.ActionKind, domain.ParameterSpec{
		Name: "mode", Kind: domain.EnumKind, Required: true,
		Choices: []string{"short", "a very long selected environment name", "last"},
	})
	m := browser(t, value, nil)
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 24})

	m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	content := ansi.Strip(m.View().Content)
	var selectedRow string
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "▸ mode") {
			selectedRow = strings.TrimRight(line, " ")
		}
	}

	assert.Equal(t, "▸ mode  … ‹a v…› …", selectedRow)
}

func TestShortChoiceControlsPreserveAllChoices(t *testing.T) {
	cases := []struct {
		name      string
		parameter domain.ParameterSpec
		expected  string
	}{
		{name: "enum", parameter: domain.ParameterSpec{
			Name: "mode", Kind: domain.EnumKind, Required: true, Choices: []string{"fast", "slow"},
		}, expected: "▸ mode  fast ‹slow›"},
		{name: "empty enum choice", parameter: domain.ParameterSpec{
			Name: "mode", Kind: domain.EnumKind, Required: true, Choices: []string{"fast", ""},
		}, expected: `▸ mode  fast ‹""›`},
		{name: "boolean", parameter: domain.ParameterSpec{
			Name: "mode", Kind: domain.BoolKind, Required: true,
		}, expected: "▸ mode  false ‹true›"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			m := browser(t, capability(t, domain.ActionKind, test.parameter), nil)

			m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
			rows := m.overlay()

			require.Len(t, rows, 2)
			assert.Equal(t, test.expected, strings.TrimRight(ansi.Strip(rows[1]), " "))
		})
	}
}

func TestLongEnumChoicesFitMinimumTerminalWidth(t *testing.T) {
	value := capability(t, domain.ActionKind, domain.ParameterSpec{
		Name: "mode", Kind: domain.EnumKind, Required: true,
		Choices: []string{strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)},
	})
	m := browser(t, value, nil)
	m.Update(tea.WindowSizeMsg{Width: 24, Height: 24})
	expected := []string{"▸ mode  ‹aaaaa…› …", "▸ mode  … ‹bbb…› …", "▸ mode  … ‹ccccc…›"}
	for _, row := range expected {
		content := ansi.Strip(m.View().Content)
		var selectedRow string
		for _, line := range strings.Split(content, "\n") {
			if strings.HasPrefix(line, "▸ mode") {
				selectedRow = strings.TrimRight(line, " ")
			}
		}

		assert.Equal(t, row, selectedRow)
		m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	}
}

func TestInvalidPastedChoiceDoesNotSelectAValidChoice(t *testing.T) {
	cases := []struct {
		name      string
		parameter domain.ParameterSpec
		expected  string
		input     string
	}{
		{name: "enum", parameter: domain.ParameterSpec{
			Name: "mode", Kind: domain.EnumKind, Required: true, Choices: []string{"fast", "slow"},
		}, expected: "▸ mode  fast slow", input: "fastinvalid"},
		{name: "boolean", parameter: domain.ParameterSpec{
			Name: "mode", Kind: domain.BoolKind, Required: true,
		}, expected: "▸ mode  false true", input: "falseinvalid"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			m := browser(t, capability(t, domain.ActionKind, test.parameter), nil)

			m.Update(tea.PasteMsg{Content: "invalid"})
			content := ansi.Strip(m.View().Content)
			var selectedRow string
			for _, line := range strings.Split(content, "\n") {
				if strings.HasPrefix(line, "▸ mode") {
					selectedRow = strings.TrimRight(line, " ")
				}
			}
			prepare := m.prepare()
			m.Update(prepare())

			assert.Equal(t, test.expected, selectedRow)
			assert.Equal(t, test.input, m.fields[0].editor.Value())
			assert.False(t, m.prepared.Valid())
			require.Len(t, m.problems, 1)
			assert.Equal(t, domain.InvalidValueCategory, m.problems[0].Category)
			assert.Equal(t, "mode", m.problems[0].Parameter)
			assert.Contains(t, ansi.Strip(m.View().Content), "invalid_value")
		})
	}
}

func TestPastedEnumSelectsMatchingChoiceWithoutChangingSpelling(t *testing.T) {
	value := capability(t, domain.ActionKind, domain.ParameterSpec{
		Name: "mode", Kind: domain.EnumKind, Required: true, Choices: []string{"", "slow"},
	})
	m := browser(t, value, nil)

	m.Update(tea.PasteMsg{Content: "SLOW"})
	content := ansi.Strip(m.View().Content)
	prepare := m.prepare()
	m.Update(prepare())

	assert.Contains(t, content, `▸ mode  "" ‹slow›`)
	require.True(t, m.prepared.Valid())
	text, present := m.prepared.Invocation().Arguments()["mode"].Value.AsString()
	assert.True(t, present)
	assert.Equal(t, "SLOW", text)
}

func coloredText(row string) string {
	var text strings.Builder
	for _, cell := range terminalCells(row, 100, 1) {
		if cell.Style.Fg != nil {
			text.WriteString(cell.Content)
		}
	}
	return text.String()
}
