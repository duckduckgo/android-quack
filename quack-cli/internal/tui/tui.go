// Package tui browses targets, prepares capabilities, and inspects shared runs.
package tui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"strconv"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
)

// Preferences contains personal presentation settings.
type Preferences struct {
	Warnings        []string
	ShowData        bool
	GroupNamespaces bool
}

// Options supplies terminal streams, target filters, and environmental facts.
// Nil streams use Bubble Tea's terminal defaults. Environment is copied when the
// session starts. UI loads personal preferences for a selected target; nil uses
// namespace grouping. Timeout bounds each discovery, catalog, preparation, or
// app-opening operation. Zero means no limit, and Run rejects a negative Timeout.
// ShowData enables structured data initially, overriding personal preferences.
// The session toggle remains available and survives target loads when ShowData is true.
// Runs last until completion or cancellation.
// The caller retains stream ownership.
type Options struct {
	Version     string
	ShowData    bool
	Input       io.Reader
	Output      io.Writer
	Environment map[string]string
	Serial      string
	Package     string
	UI          func(target domain.Target) (Preferences, error)
	Timeout     time.Duration
}

// Run owns the interactive session until quit or context cancellation. It loads
// catalogs, prepares invocations, and executes activities through app.
// Exit cancels pending I/O, runs, and device tracking. Discovery, catalog loading,
// and preparation have separate deadlines; runs have no automatic deadline.
// Run waits for active adapter I/O to finish releasing its resources before returning.
// Device discovery may run concurrently with catalog, preparation, and execution calls.
func Run(ctx context.Context, app runner.Runner, options Options) error {
	if options.Timeout < 0 {
		return errors.New("timeout must not be negative")
	}
	session, cancel := context.WithCancel(ctx)
	m := newModel(session, app, options)
	defer func() {
		cancel()
		// Joining the I/O gate releases adapter resources before the terminal
		// session returns. Commands that have not started observe cancellation.
		m.gate <- struct{}{}
		<-m.gate
		m.trackingGate <- struct{}{}
		<-m.trackingGate
	}()
	settings := []tea.ProgramOption{tea.WithContext(session)}
	if options.Input != nil {
		settings = append(settings, tea.WithInput(options.Input))
	}
	if options.Output != nil {
		settings = append(settings, tea.WithOutput(options.Output))
	}
	_, err := tea.NewProgram(m, settings...).Run()
	return err
}

type screen uint8

const (
	targetsScreen screen = iota
	browseScreen
	formScreen
)

type field struct {
	parameter    domain.Parameter
	override     bool
	editor       textEditor
	hintIndex    int
	selectedHint int
}

func (f field) choices() []string {
	if f.parameter.Kind() == domain.BoolKind {
		return []string{"false", "true"}
	}
	return f.parameter.Choices()
}

type model struct {
	appVersion        string
	manualPicker      bool
	ctx               context.Context
	app               runner.Runner
	options           Options
	preferences       Preferences
	groupingVersion   uint64
	screen            screen
	devices           []domain.Device
	discoveryErr      error
	target            domain.Target
	targetVersion     uint64
	catalog           domain.Catalog
	capability        domain.Capability
	fields            []field
	cursor            int
	query             textinput.Model
	palette           bool
	prepared          runner.PreparedInvocation
	problems          []domain.ArgumentProblem
	resolved          map[string]domain.ResolvedArgument
	message           string
	busy              bool
	generation        uint64
	cancel            context.CancelFunc
	gate              chan struct{}
	width             int
	height            int
	activity          *activity
	trackingGate      chan struct{}
	dataVersion       uint64
	log               sessionLog
	browsing          bool
	group             string
	quitUntil         time.Time
	notice            string
	noticeVersion     uint64
	clipboard         func(text string) error
	pickerDevice      string
	spinner           spinner.Model
	formReturnCursor  int
	targetUnavailable bool
}

type ioResult struct {
	generation      uint64
	operation       string
	execute         bool
	devices         []domain.Device
	description     runner.Description
	preferences     Preferences
	groupingVersion uint64
	dataVersion     uint64
	prepared        runner.PreparedInvocation
	err             error
}

func newModel(ctx context.Context, app runner.Runner, options Options) *model {
	options.Environment = maps.Clone(options.Environment)
	query := textinput.New()
	query.Prompt = "> "
	query.Placeholder = "search actions and recipes, / for commands"
	styles := query.Styles()
	styles.Focused.Prompt = promptStyle
	styles.Blurred.Prompt = promptStyle
	query.SetStyles(styles)
	query.SetWidth(68)
	m := &model{
		ctx:          ctx,
		app:          app,
		options:      options,
		preferences:  Preferences{ShowData: options.ShowData, GroupNamespaces: true},
		query:        query,
		gate:         make(chan struct{}, 1),
		trackingGate: make(chan struct{}, 1),
		width:        80,
		height:       24,
		clipboard:    clipboard.WriteAll,
		spinner:      spinner.New(spinner.WithSpinner(spinner.Dot)),
	}
	m.log.resize(m.width, m.logHeight())
	m.log.add(header(m.options.Version))
	return m
}

func (m *model) Init() tea.Cmd { return tea.Batch(m.discover(), m.trackLater(), m.query.Focus()) }

func (m *model) invalidate() {
	if m.activity != nil {
		m.activity.close()
		m.activity = nil
	}
	// Reject late results from an operation superseded by edits or navigation.
	m.generation++
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.busy = false
	m.prepared = runner.PreparedInvocation{}
	m.message = ""
}

func (m *model) operation(name string, work func(ctx context.Context) ioResult) tea.Cmd {
	m.invalidate()
	ctx, cancel := runner.WithLimit(m.ctx, m.options.Timeout)
	m.cancel = cancel
	m.busy = true
	generation := m.generation
	return func() tea.Msg {
		defer cancel()
		select {
		case m.gate <- struct{}{}:
		case <-ctx.Done():
			return ioResult{generation: generation, operation: name, err: ctx.Err()}
		}
		defer func() { <-m.gate }()
		if err := ctx.Err(); err != nil {
			return ioResult{generation: generation, operation: name, err: err}
		}
		result := work(ctx)
		result.generation = generation
		result.operation = name
		return result
	}
}

func (m *model) discover() tea.Cmd {
	m.targetVersion++
	m.screen = targetsScreen
	m.query.SetValue("")
	m.query.Placeholder = "pick a device"
	m.pickerDevice = ""
	if !m.manualPicker {
		m.target = domain.Target{}
		m.appVersion = ""
		m.catalog = domain.Catalog{}
	}
	m.cursor = 0
	app := m.app
	return m.operation("discover", func(ctx context.Context) ioResult {
		devices, err := app.Catalog.Discover(ctx)
		return ioResult{devices: devices, err: err}
	})
}

func (m *model) describe(target domain.Target) tea.Cmd {
	m.targetVersion++
	m.target = target
	m.appVersion = ""
	m.targetUnavailable = false
	m.screen = browseScreen
	m.cursor = 0
	m.query.SetValue("")
	m.browsing = false
	m.group = ""
	m.query.Placeholder = "search actions and recipes, / for commands"
	m.catalog = domain.Catalog{}
	app, ui := m.app, m.options.UI
	preferences := m.preferences
	groupingVersion := m.groupingVersion
	dataVersion := m.dataVersion
	return m.operation("describe", func(ctx context.Context) ioResult {
		description, err := app.Describe(ctx, target)
		if err == nil && ui != nil {
			preferences, err = ui(target)
		}
		return ioResult{
			description:     description,
			preferences:     preferences,
			groupingVersion: groupingVersion,
			dataVersion:     dataVersion,
			err:             err,
		}
	})
}

func (m *model) prepare() tea.Cmd {
	m.resolve()
	request := domain.Invocation{Serial: m.target.Serial, Package: m.target.Package, Name: m.capability.ID().Name(),
		Kind: m.capability.ID().Kind(), Inputs: m.inputs()}
	app, environment := m.app, m.options.Environment
	return m.operation("prepare", func(ctx context.Context) ioResult {
		prepared, err := app.Prepare(ctx, request, environment)
		return ioResult{prepared: prepared, err: err}
	})
}

func (m *model) inputs() map[string]domain.Input {
	inputs := map[string]domain.Input{}
	for _, field := range m.fields {
		if field.override {
			inputs[field.parameter.Name()] = domain.TextInput(field.editor.Value())
		}
	}
	return inputs
}

func (m *model) resolve() []domain.ArgumentProblem {
	facts := domain.ArgumentContext{Environment: m.options.Environment}
	if m.app.TargetVariables != nil {
		facts.TargetVariables = m.app.TargetVariables(m.target)
	}
	resolved, problems := domain.ResolveArguments(m.capability.Parameters(), m.inputs(), facts)
	m.resolved = resolved
	return problems
}

func (m *model) open(capability domain.Capability) tea.Cmd {
	m.invalidatePreparation()
	m.capability = capability
	m.formReturnCursor = m.cursor
	m.screen = formScreen
	m.cursor = 0
	m.fields = nil
	for _, parameter := range capability.Parameters() {
		editor := textEditor{}
		editor.SetWidth(m.fieldWidth())
		switch parameter.Kind() {
		case domain.StringListKind:
			editor.Placeholder = `["eu","us"] or []`
		case domain.BoolKind:
			editor.SetValue("false")
		case domain.EnumKind:
			editor.SetValue(parameter.Choices()[0])
		}
		m.fields = append(m.fields, field{parameter: parameter, editor: editor, selectedHint: -1})
	}
	problems := m.resolve()
	for i := range m.fields {
		f := &m.fields[i]
		if argument, ok := m.resolved[f.parameter.Name()]; ok && !argument.EnvironmentDerived {
			switch f.parameter.Kind() {
			case domain.BoolKind:
				if value, present := argument.Value.AsBool(); present {
					f.editor.SetValue(strconv.FormatBool(value))
				}
			case domain.EnumKind:
				if value, present := argument.Value.AsString(); present {
					f.editor.SetValue(value)
				}
			}
		}
		for _, problem := range problems {
			if problem.Parameter == m.fields[i].parameter.Name() {
				m.fields[i].override = true
			}
		}
	}
	m.resolve()
	m.query.Blur()
	return m.focusField()
}

func (m *model) focusField() tea.Cmd {
	for i := range m.fields {
		m.fields[i].editor.Blur()
		m.fields[i].selectedHint = -1
	}
	if m.cursor < len(m.fields) {
		return m.fields[m.cursor].editor.Focus()
	}
	return nil
}

func displayArgument(argument domain.ResolvedArgument) string {
	if argument.EnvironmentDerived {
		return "********"
	}
	value := argument.Value
	if !value.Present() {
		return "(absent)"
	}
	switch value.Kind() {
	case domain.StringKind:
		text, _ := value.AsString()
		return strconv.Quote(text)
	case domain.IntKind:
		number, _ := value.AsInt()
		return strconv.FormatInt(int64(number), 10)
	case domain.LongKind:
		number, _ := value.AsLong()
		return strconv.FormatInt(number, 10)
	case domain.DoubleKind:
		number, _ := value.AsDouble()
		return strconv.FormatFloat(number, 'g', -1, 64)
	case domain.NumberKind:
		number, _ := value.AsNumber()
		return strconv.FormatFloat(number, 'g', -1, 64)
	case domain.BigIntKind:
		number, _ := value.AsBigInt()
		return number.String()
	case domain.BoolKind:
		boolean, _ := value.AsBool()
		return strconv.FormatBool(boolean)
	case domain.StringListKind:
		list, _ := value.AsStringList()
		if list == nil {
			list = []string{}
		}
		data, _ := json.Marshal(list)
		return string(data)
	}
	return ""
}
