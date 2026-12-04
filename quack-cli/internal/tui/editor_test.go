package tui

import (
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPastedListControlsReachSharedValidationUnchanged(t *testing.T) {
	cases := []struct {
		name    string
		text    string
		display string
	}{
		{name: "newline", text: "[\"a\nb\"]", display: `["a\nb"]`},
		{name: "tab", text: "[\"a\tb\"]", display: `["a\tb"]`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			value := capability(t, domain.RecipeKind, domain.ParameterSpec{Name: "regions", Kind: domain.StringListKind})
			m := browser(t, value, nil)
			m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})

			m.Update(tea.PasteMsg{Content: test.text})
			cmd := m.prepare()
			m.Update(cmd())

			assert.Equal(t, test.text, m.fields[0].editor.Value())
			assert.Contains(t, ansi.Strip(m.View().Content), test.display)
			assert.False(t, m.prepared.Valid())
			require.Len(t, m.problems, 1)
			assert.Equal(t, domain.InvalidValueCategory, m.problems[0].Category)
			assert.Equal(t, "regions", m.problems[0].Parameter)
		})
	}
}

func TestPastedMultilineStringPreparesExactText(t *testing.T) {
	value := capability(t, domain.ActionKind, domain.ParameterSpec{Name: "label", Kind: domain.StringKind})
	m := browser(t, value, nil)
	m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	text := "first\nsecond\t世界\x00"

	m.Update(tea.PasteMsg{Content: text})
	cmd := m.prepare()
	m.Update(cmd())

	require.True(t, m.prepared.Valid())
	actual, present := m.prepared.Invocation().Arguments()["label"].Value.AsString()
	assert.True(t, present)
	assert.Equal(t, text, actual)
}

func TestEnumControlPreparesLiteralNewlineChoice(t *testing.T) {
	value := capability(t, domain.ActionKind, domain.ParameterSpec{Name: "mode", Kind: domain.EnumKind,
		Choices: []string{"first", "second\nline"}})
	m := browser(t, value, nil)
	m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})

	m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	cmd := m.prepare()
	m.Update(cmd())

	require.True(t, m.prepared.Valid())
	actual, present := m.prepared.Invocation().Arguments()["mode"].Value.AsString()
	assert.True(t, present)
	assert.Equal(t, "second\nline", actual)
}

func TestEditorCorrectsTextAtRuneBoundaries(t *testing.T) {
	editor := textEditor{}
	editor.Focus()
	editor.SetValue("a世界z")

	editor, _ = editor.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	editor, _ = editor.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	editor, _ = editor.Update(tea.KeyPressMsg{Code: 'é', Text: "é"})
	editor, _ = editor.Update(tea.KeyPressMsg{Code: tea.KeyHome})
	editor, _ = editor.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	editor, _ = editor.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	editor, _ = editor.Update(tea.KeyPressMsg{Code: '!', Text: "!"})

	assert.Equal(t, "世éz!", editor.Value())
}

func TestEditorScrollsToVisibleCursorWithoutChangingText(t *testing.T) {
	editor := textEditor{}
	editor.Focus()
	editor.SetWidth(5)
	editor.SetValue("abcdef")

	end := editor.View()
	editor, _ = editor.Update(tea.KeyPressMsg{Code: tea.KeyHome})
	start := editor.View()

	assert.Equal(t, "cdef\x1b[7m \x1b[0m", end)
	assert.Equal(t, "\x1b[7ma\x1b[0mbcde", start)
	assert.Equal(t, "abcdef", editor.Value())
}

func TestEditorMovesAndDeletesWholeUnicodeWords(t *testing.T) {
	editor := textEditor{}
	editor.Focus()
	editor.SetValue("alpha 世界 beta")

	editor, _ = editor.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt})
	editor, _ = editor.Update(tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModAlt})
	editor, _ = editor.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	editor, _ = editor.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt})
	editor, _ = editor.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	editor, _ = editor.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModAlt})
	editor, _ = editor.Update(tea.KeyPressMsg{Code: '!', Text: "!"})

	assert.Equal(t, "alpha!", editor.Value())
}
