package tui

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOverridePreservesExplicitEmptyAndMasksFallback(t *testing.T) {
	value := capability(
		t,
		domain.ActionKind,
		domain.ParameterSpec{Name: "token", Kind: domain.StringKind, Environment: "TOKEN", Required: true},
	)
	m := browser(t, value, map[string]string{"TOKEN": "private-value"})
	before := ansi.Strip(m.View().Content)

	m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	cmd := m.prepare()
	m.Update(cmd())

	assert.Contains(t, before, "environment: ********")
	assert.NotContains(t, before, "private-value")
	require.True(t, m.prepared.Valid())
	argument := m.prepared.Invocation().Arguments()["token"]
	text, present := argument.Value.AsString()
	assert.True(t, present)
	assert.Equal(t, "", text)
	assert.Equal(t, domain.ExplicitSource, argument.Source)
}

func TestInvalidPastedListRemainsVisibleBesideSharedProblem(t *testing.T) {
	value := capability(t, domain.RecipeKind, domain.ParameterSpec{Name: "regions", Kind: domain.StringListKind, Required: true})
	m := browser(t, value, nil)
	m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})

	m.Update(tea.PasteMsg{Content: `["eu",`})
	cmd := m.prepare()
	m.Update(cmd())

	assert.False(t, m.prepared.Valid())
	assert.Contains(t, ansi.Strip(m.View().Content), `["eu",`)
	assert.Contains(t, ansi.Strip(m.View().Content), "invalid_value: parameter \"regions\"")
	require.Len(t, m.problems, 1)
	assert.Equal(t, "regions", m.problems[0].Parameter)
}

func TestEditRejectsStalePreparationResult(t *testing.T) {
	value := capability(t, domain.ActionKind, domain.ParameterSpec{Name: "label", Kind: domain.StringKind})
	m := browser(t, value, nil)
	m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	cmd := m.prepare()
	result := cmd()

	m.Update(tea.PasteMsg{Content: "new label"})
	m.Update(result)

	assert.False(t, m.prepared.Valid())
	assert.Contains(t, ansi.Strip(m.View().Content), "new label")
	assert.NotContains(t, ansi.Strip(m.View().Content), "Prepared invocation is valid")
}

func TestListHintIsAcceptedAsJSONArrayWithoutRestrictingText(t *testing.T) {
	value := capability(t, domain.ActionKind, domain.ParameterSpec{Name: "regions", Kind: domain.StringListKind, Hints: []string{"eu"}})
	m := browser(t, value, nil)
	m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})

	m.Update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModAlt})
	first := m.fields[0].editor.Value()
	m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m.Update(tea.PasteMsg{Content: `["elsewhere"]`})
	cmd := m.prepare()
	m.Update(cmd())

	assert.Equal(t, `["eu"]`, first)
	require.True(t, m.prepared.Valid())
	list, present := m.prepared.Invocation().Arguments()["regions"].Value.AsStringList()
	assert.True(t, present)
	assert.Equal(t, []string{"elsewhere"}, list)
}

func TestManualTargetPickerIgnoresStartupFilter(t *testing.T) {
	value := capability(t, domain.ActionKind)
	m := browser(t, value, nil)
	m.options.Serial = "different-device"
	m.manualPicker = true

	cmd := m.discover()
	_, next := m.Update(cmd())

	assert.Nil(t, next)
	assert.Contains(t, ansi.Strip(m.View().Content), "▸ device-1")
	assert.Contains(t, ansi.Strip(m.View().Content), "pick a device")
}

func TestTargetCommandLeavesSearchBeforePicking(t *testing.T) {
	value := capability(t, domain.ActionKind)
	m := browser(t, value, nil)
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m.Update(tea.PasteMsg{Content: "device"})
	_, discover := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, discover)
	m.Update(discover())

	_, describe := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	require.NotNil(t, describe)
	m.Update(describe())
	assert.Contains(t, ansi.Strip(m.View().Content), "com.example.debug")
	assert.NotContains(t, ansi.Strip(m.View().Content), "pick a device")
}

func TestEmptyListFallbackDisplaysJSONArray(t *testing.T) {
	list, err := domain.StringListValue(nil)
	require.NoError(t, err)
	value := capability(t, domain.ActionKind, domain.ParameterSpec{Name: "regions", Kind: domain.StringListKind, Default: list})
	m := browser(t, value, nil)

	content := ansi.Strip(m.View().Content)

	assert.Contains(t, content, "default: []")
	assert.NotContains(t, content, "null")
}

func TestSearchKeysDuringCatalogLoadingDoNotCancelDescription(t *testing.T) {
	value := capability(t, domain.ActionKind)
	m := browser(t, value, nil)
	cmd := m.describe(m.target)

	m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m.Update(cmd())

	assert.False(t, m.busy)
	assert.Contains(t, ansi.Strip(m.View().Content), "com.example.debug")
	assert.NotContains(t, ansi.Strip(m.View().Content), "context canceled")
}

func TestGroupingCommandDoesNotCancelCatalogLoading(t *testing.T) {
	value := capability(t, domain.ActionKind)
	m := browser(t, value, nil)
	load := m.describe(m.target)
	m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	m.Update(tea.PasteMsg{Content: "group"})

	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m.Update(load())

	assert.Contains(t, ansi.Strip(m.View().Content), "com.example.debug")
	assert.NotContains(t, ansi.Strip(m.View().Content), "context canceled")
	assert.False(t, m.busy)
	assert.False(t, m.preferences.GroupNamespaces)
}

func TestBooleanControlPreparesExplicitFalse(t *testing.T) {
	value := capability(t, domain.RecipeKind, domain.ParameterSpec{Name: "enabled", Kind: domain.BoolKind, Required: true})
	m := browser(t, value, nil)

	cmd := m.prepare()
	m.Update(cmd())

	require.True(t, m.prepared.Valid())
	argument := m.prepared.Invocation().Arguments()["enabled"]
	boolean, present := argument.Value.AsBool()
	assert.True(t, present)
	assert.False(t, boolean)
	assert.Equal(t, domain.ExplicitSource, argument.Source)
}

func TestEnumControlChoosesExplicitEmpty(t *testing.T) {
	value := capability(
		t,
		domain.RecipeKind,
		domain.ParameterSpec{Name: "mode", Kind: domain.EnumKind, Choices: []string{"fast", ""}, Required: true},
	)
	m := browser(t, value, nil)

	m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	cmd := m.prepare()
	m.Update(cmd())

	require.True(t, m.prepared.Valid())
	argument := m.prepared.Invocation().Arguments()["mode"]
	text, present := argument.Value.AsString()
	assert.True(t, present)
	assert.Equal(t, "", text)
	assert.Equal(t, domain.ExplicitSource, argument.Source)
}

func TestEnumControlCyclesFromDefaultIgnoringCase(t *testing.T) {
	cases := []struct {
		name        string
		choice      string
		defaultText string
	}{
		{name: "ASCII", choice: "fast", defaultText: "FAST"},
		{name: "Unicode", choice: "I", defaultText: "ı"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defaultValue, err := domain.StringValue(tc.defaultText)
			require.NoError(t, err)
			value := capability(t, domain.ActionKind, domain.ParameterSpec{
				Name: "mode", Kind: domain.EnumKind, Choices: []string{tc.choice, "slow"}, Default: defaultValue,
			})
			m := browser(t, value, nil)

			m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
			cmd := m.prepare()
			m.Update(cmd())

			require.True(t, m.prepared.Valid())
			argument := m.prepared.Invocation().Arguments()["mode"]
			text, present := argument.Value.AsString()
			assert.True(t, present)
			assert.Equal(t, "slow", text)
			assert.Equal(t, domain.ExplicitSource, argument.Source)
		})
	}
}

func TestCapabilityChangeRejectsPriorPreparedResult(t *testing.T) {
	action := capability(t, domain.ActionKind)
	recipe := capability(t, domain.RecipeKind)
	m := browser(t, action, nil)
	cmd := m.prepare()
	result := cmd()

	m.open(recipe)
	m.Update(result)

	assert.False(t, m.prepared.Valid())
	assert.Contains(t, ansi.Strip(m.View().Content), "debug.inspect ƒ")
	assert.NotContains(t, ansi.Strip(m.View().Content), "Prepared invocation is valid")
}

func TestTargetChangeRejectsPriorPreparedResult(t *testing.T) {
	value := capability(t, domain.ActionKind)
	m := browser(t, value, nil)
	cmd := m.prepare()
	result := cmd()

	m.describe(domain.Target{Serial: "device-2", Package: "com.example.other"})
	m.Update(result)

	assert.False(t, m.prepared.Valid())
	assert.Contains(t, ansi.Strip(m.View().Content), "com.example.other · device-2")
	assert.NotContains(t, ansi.Strip(m.View().Content), "Prepared invocation is valid")
}

func TestDescriptionForwardsAppVersionToTitle(t *testing.T) {
	m := sampleBrowser(t)
	m.app.Catalog = catalogClient{catalog: m.catalog, appVersion: "2.4.0"}
	describe := m.describe(m.target)

	m.Update(describe())
	rows := strings.Split(ansi.Strip(m.View().Content), "\n")

	assert.Equal(t, "quack · com.duckduckgo.quack.sample 2.4.0 · emulator-5554", rows[len(rows)-5])
}

func TestTargetChangeClearsVersionAndRejectsStaleDescription(t *testing.T) {
	m := sampleBrowser(t)
	m.app.Catalog = catalogClient{catalog: m.catalog, appVersion: "2.4.0"}
	first := m.describe(m.target)
	stale := first()
	m.Update(stale)
	m.app.Catalog = catalogClient{catalog: m.catalog, appVersion: "3.0.0"}
	second := m.describe(domain.Target{Serial: "device-2", Package: "com.example.other"})

	m.Update(stale)
	pending := ansi.Strip(m.View().Content)
	m.Update(second())
	rows := strings.Split(ansi.Strip(m.View().Content), "\n")

	assert.NotContains(t, pending, "2.4.0")
	assert.Equal(t, "quack · com.example.other 3.0.0 · device-2", rows[len(rows)-5])
}

func TestTitleEscapesControlCharactersInAppVersion(t *testing.T) {
	m := sampleBrowser(t)
	m.app.Catalog = catalogClient{catalog: m.catalog, appVersion: "2.4\n\x1b[31m"}
	describe := m.describe(m.target)

	m.Update(describe())
	rows := strings.Split(ansi.Strip(m.View().Content), "\n")

	assert.Len(t, rows, 24)
	assert.Equal(t, `quack · com.duckduckgo.quack.sample 2.4\n\x1b[31m · emulator-5554`, rows[len(rows)-5])
}

func TestShowDataOptionOverridesPreferencesAndRemainsToggleable(t *testing.T) {
	cases := []struct {
		name       string
		override   bool
		configured bool
		want       bool
	}{
		{"default hidden", false, false, false},
		{"configured visible", false, true, true},
		{"override hidden config", true, false, true},
		{"override visible config", true, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := browser(t, capability(t, domain.ActionKind), nil)
			m := newModel(context.Background(), base.app, Options{
				ShowData: tc.override,
				UI: func(target domain.Target) (Preferences, error) {
					return Preferences{ShowData: tc.configured, GroupNamespaces: true}, nil
				},
			})
			t.Cleanup(m.invalidate)

			load := m.describe(base.target)
			m.Update(load())

			assert.Equal(t, tc.want, m.preferences.ShowData)

			m.executeCommand("/data")

			assert.Equal(t, !tc.want, m.preferences.ShowData)
		})
	}
}

func TestShowDataOverridePreservesToggleDuringAndAfterTargetLoads(t *testing.T) {
	base := browser(t, capability(t, domain.ActionKind), nil)
	m := newModel(context.Background(), base.app, Options{
		ShowData: true,
		UI: func(target domain.Target) (Preferences, error) {
			return Preferences{ShowData: true, GroupNamespaces: true}, nil
		},
	})
	t.Cleanup(m.invalidate)
	load := m.describe(base.target)

	m.executeCommand("/data")
	m.Update(load())

	assert.False(t, m.preferences.ShowData)

	reload := m.describe(base.target)
	m.Update(reload())
	change := m.describe(domain.Target{Serial: "device-2", Package: "com.example.other"})
	m.Update(change())

	assert.False(t, m.preferences.ShowData)

	m.executeCommand("/data")
	reload = m.describe(m.target)
	m.Update(reload())

	assert.True(t, m.preferences.ShowData)
}

type slowCatalog struct {
	catalogClient
	delay time.Duration
}

func (c slowCatalog) Discover(ctx context.Context) ([]domain.Device, error) {
	select {
	case <-time.After(c.delay):
		return c.catalogClient.Discover(ctx)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestInvalidateStopsAnOperationWithoutTimeout(t *testing.T) {
	m := browser(t, capability(t, domain.ActionKind), nil)
	m.app.Catalog = slowCatalog{catalogClient: m.app.Catalog.(catalogClient), delay: time.Hour}
	m.options.Timeout = 0
	prepare := m.prepare()
	results := make(chan tea.Msg, 1)
	go func() { results <- prepare() }()

	m.invalidate()

	select {
	case result := <-results:
		assert.ErrorIs(t, result.(ioResult).err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("the superseded operation kept running")
	}
}

func TestRunRejectsNegativeTimeoutBeforeStarting(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var output bytes.Buffer

	err := Run(ctx, runner.Runner{}, Options{Input: strings.NewReader(""), Output: &output, Timeout: -time.Second})

	require.Error(t, err)
	assert.Empty(t, output.String())
}

func TestTimeoutLimitsOperationsUnlessZero(t *testing.T) {
	for _, tc := range []struct {
		name     string
		timeout  time.Duration
		prepared bool
	}{
		{"limited", 10 * time.Millisecond, false},
		{"zero", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := browser(t, capability(t, domain.ActionKind), nil)
			m.app.Catalog = slowCatalog{catalogClient: m.app.Catalog.(catalogClient), delay: 100 * time.Millisecond}
			m.options.Timeout = tc.timeout

			m.Update(m.prepare()())

			assert.Equal(t, tc.prepared, m.prepared.Valid())
		})
	}
}
