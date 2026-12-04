package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParameterDescriptionsRemainVisibleWhileEditingAndAfterSubmission(t *testing.T) {
	value := capability(t, domain.ActionKind, domain.ParameterSpec{
		Name: "regions", Kind: domain.StringListKind, Required: true, Description: "Regions included in the run.",
	})
	m := browser(t, value, nil)
	if dir := os.Getenv("QUACK_CAPTURE_DIR"); dir != "" {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "form-initial.ansi"), []byte(m.View().Content), 0o644))
	}

	m.Update(tea.PasteMsg{Content: `["eu",`})
	editing := ansi.Strip(strings.Join(m.overlay(), "\n"))
	if dir := os.Getenv("QUACK_CAPTURE_DIR"); dir != "" {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "form-editing.ansi"), []byte(m.View().Content), 0o644))
	}
	prepare := m.prepare()
	m.Update(prepare())
	submitted := ansi.Strip(strings.Join(m.overlay(), "\n"))

	assert.Contains(t, editing, "Regions included in the run.")
	assert.NotContains(t, editing, "invalid_value")
	assert.Contains(t, submitted, "Regions included in the run.")
	assert.NotContains(t, submitted, "invalid_value")
	assert.Contains(t, ansi.Strip(m.View().Content), "invalid_value")
	assert.False(t, m.prepared.Valid())
}

func TestCapabilityChoicesUsePlainActionsAndFunctionMarkedRecipes(t *testing.T) {
	action := capability(t, domain.ActionKind)
	recipe := capability(t, domain.RecipeKind)
	catalog, err := domain.NewCatalog([]domain.Capability{action, recipe})
	require.NoError(t, err)
	m := browser(t, action, nil)
	m.catalog = catalog
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	m.Update(tea.PasteMsg{Content: "debug.inspect"})
	var rows []string
	for _, row := range m.overlay() {
		rows = append(rows, strings.TrimRight(ansi.Strip(row), " "))
	}

	assert.Equal(t, []string{"  debug.inspect", "▸ debug.inspect ƒ"}, rows)
}

func TestHintNavigationUsesCtrlPAndCtrlNWithoutPreparing(t *testing.T) {
	value := capability(
		t,
		domain.ActionKind,
		domain.ParameterSpec{Name: "profile", Kind: domain.StringKind, Hints: []string{"Work", "Workplace"}},
		domain.ParameterSpec{Name: "label", Kind: domain.StringKind},
	)
	m := browser(t, value, nil)

	m.Update(tea.PasteMsg{Content: "wor"})
	_, up := m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	selected := ansi.Strip(strings.Join(m.overlay(), "\n"))
	_, down := m.Update(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	prepare := m.prepare()
	m.Update(prepare())

	assert.Nil(t, up)
	assert.Nil(t, down)
	assert.Contains(t, selected, "▸ Workplace")
	require.True(t, m.prepared.Valid())
	text, present := m.prepared.Invocation().Arguments()["profile"].Value.AsString()
	assert.True(t, present)
	assert.Equal(t, "Work", text)
}

func TestLeavingAFieldClearsItsHintSelectionWithoutChangingText(t *testing.T) {
	value := capability(
		t,
		domain.ActionKind,
		domain.ParameterSpec{Name: "profile", Kind: domain.StringKind, Hints: []string{"Work", "Workplace"}},
		domain.ParameterSpec{Name: "label", Kind: domain.StringKind},
	)
	m := browser(t, value, nil)

	m.Update(tea.PasteMsg{Content: "wor"})
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	prepare := m.prepare()
	m.Update(prepare())

	require.True(t, m.prepared.Valid())
	text, present := m.prepared.Invocation().Arguments()["profile"].Value.AsString()
	assert.True(t, present)
	assert.Equal(t, "wor", text)
}

func TestArrowFieldNavigationKeepsExactEditedValues(t *testing.T) {
	value := capability(
		t,
		domain.ActionKind,
		domain.ParameterSpec{Name: "label", Kind: domain.StringKind, Required: true},
		domain.ParameterSpec{Name: "regions", Kind: domain.StringListKind, Required: true},
	)
	m := browser(t, value, nil)

	m.Update(tea.PasteMsg{Content: "alpha"})
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m.Update(tea.PasteMsg{Content: `["eu"]`})
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: '!', Text: "!"})
	prepare := m.prepare()
	m.Update(prepare())

	require.True(t, m.prepared.Valid())
	args := m.prepared.Invocation().Arguments()
	label, present := args["label"].Value.AsString()
	assert.True(t, present)
	assert.Equal(t, "a!lpha", label)
	regions, present := args["regions"].Value.AsStringList()
	assert.True(t, present)
	assert.Equal(t, []string{"eu"}, regions)
}

func TestBooleanNavigationStartsFromTheDisplayedDefault(t *testing.T) {
	value := capability(t, domain.ActionKind, domain.ParameterSpec{
		Name: "enabled", Kind: domain.BoolKind, Default: domain.BoolValue(true), Description: "Enable the feature.",
	})
	m := browser(t, value, nil)

	m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	options := ansi.Strip(strings.Join(m.overlay(), "\n"))
	prepare := m.prepare()
	m.Update(prepare())

	require.True(t, m.prepared.Valid())
	enabled, present := m.prepared.Invocation().Arguments()["enabled"].Value.AsBool()
	assert.True(t, present)
	assert.False(t, enabled)
	assert.Contains(t, options, "‹false› true")
	assert.Contains(t, options, "Enable the feature.")
}

func TestEnumNavigationStartsFromTheDisplayedDefault(t *testing.T) {
	fallback, err := domain.StringValue("us")
	require.NoError(t, err)
	value := capability(t, domain.ActionKind, domain.ParameterSpec{
		Name:        "region",
		Kind:        domain.EnumKind,
		Choices:     []string{"eu", "us"},
		Default:     fallback,
		Description: "Region receiving the request.",
	})
	m := browser(t, value, nil)

	m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	options := ansi.Strip(strings.Join(m.overlay(), "\n"))
	prepare := m.prepare()
	m.Update(prepare())

	require.True(t, m.prepared.Valid())
	region, present := m.prepared.Invocation().Arguments()["region"].Value.AsString()
	assert.True(t, present)
	assert.Equal(t, "eu", region)
	assert.Contains(t, options, "‹eu› us")
	assert.Contains(t, options, "Region receiving the request.")
}

func TestCyclingHintsClearsThePreviousSelectionWhenMatchesShrink(t *testing.T) {
	value := capability(
		t,
		domain.ActionKind,
		domain.ParameterSpec{Name: "profile", Kind: domain.StringKind, Hints: []string{"Work", "Workplace"}},
		domain.ParameterSpec{Name: "label", Kind: domain.StringKind},
	)
	m := browser(t, value, nil)

	m.Update(tea.PasteMsg{Content: "wor"})
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModAlt})
	m.Update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModAlt})
	prepare := m.prepare()
	m.Update(prepare())

	assert.NotPanics(t, func() { m.View() })
	require.True(t, m.prepared.Valid())
	profile, present := m.prepared.Invocation().Arguments()["profile"].Value.AsString()
	assert.True(t, present)
	assert.Equal(t, "Workplace", profile)
}
