package recipe

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"math/big"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
)

type registeredRecipe struct {
	capability domain.Capability
	run        goja.Callable
}

type executionSession struct {
	vm                  *goja.Runtime
	facts               runner.RecipeEnvironment
	recipes             map[string]registeredRecipe
	order               []string
	selected            map[string]bool
	registered          map[string]string
	module              string
	active              bool
	closed              bool
	initializationError error
	invocation          domain.PreparedInvocation
	call                runner.ActionCall
	onEvent             func(event domain.Event) error
	ctx                 context.Context
	remote              domain.RemoteState
	fatal               *domain.Outcome
	secrets             map[string]bool
	steps               domain.StepID
	// failures maps each failed step's thrown error to the step, so Execute can
	// tell whether that failure escaped the recipe.
	failures map[*goja.Object]domain.StepID
}

// Start initializes an independent runtime from the compiled source snapshot.
// Initialization is bounded by ctx and five seconds. The caller must Close the
// session after Execute returns. Environment maps are copied before retention.
func (p *Program) Start(ctx context.Context, facts runner.RecipeEnvironment) (runner.RecipeSession, error) {
	if p == nil || !p.valid || len(p.files) == 0 {
		return nil, errors.New("recipe program has no executable sources")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return p.newSession(ctx, facts)
}

func (p *Program) newSession(ctx context.Context, facts runner.RecipeEnvironment) (*executionSession, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	facts.Environment = maps.Clone(facts.Environment)
	facts.TargetVariables = maps.Clone(facts.TargetVariables)
	s := &executionSession{
		vm: goja.New(), facts: facts, recipes: map[string]registeredRecipe{}, selected: map[string]bool{},
		registered: map[string]string{}, secrets: map[string]bool{}, remote: domain.RemoteNotSent,
		failures: map[*goja.Object]domain.StepID{},
	}
	s.vm.SetMaxCallStackSize(10000)
	for _, path := range p.files {
		s.selected[path] = true
	}
	if err := installJSON(s.vm); err != nil {
		return nil, err
	}
	if err := s.installAPI(); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { s.vm.Interrupt(ctx.Err()) })
	defer stop()
	for i, module := range p.modules {
		s.module = p.files[i]
		if _, err := s.vm.RunProgram(module); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			message := "recipe initialization failed"
			// A failure to describe the error keeps the generic message.
			_ = s.vm.Try(func() { message = err.Error() })
			return nil, &Diagnostic{File: s.module, Message: message}
		}
		if s.initializationError != nil {
			return nil, s.initializationError
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *executionSession) installAPI() error {
	api := s.vm.NewObject()
	for name, value := range map[string]any{
		"recipe":    s.register,
		"runAction": s.runAction,
		"log": func(call goja.FunctionCall) goja.Value {
			s.effect()
			var data json.RawMessage
			if len(call.Arguments) > 1 {
				var err error
				data, err = stringifyJSON(s.vm, call.Argument(1))
				if err != nil {
					panic(s.vm.NewTypeError(err.Error()))
				}
			}
			s.perform("log", helperArguments{Message: s.text(call.Argument(0)), Data: data})
			return goja.Undefined()
		},
		"wait": func(value goja.Value) {
			s.effect()
			milliseconds := value.ToFloat()
			if value.ExportType() != nil {
				if text, ok := value.Export().(string); ok {
					duration, err := time.ParseDuration(text)
					if err != nil {
						panic(s.vm.NewTypeError("invalid wait duration"))
					}
					milliseconds = float64(duration) / float64(time.Millisecond)
				}
			}
			if milliseconds < 0 || milliseconds > float64(1<<63-1) || milliseconds != float64(int64(milliseconds)) {
				panic(s.vm.NewTypeError("wait requires nonnegative integer milliseconds"))
			}
			label := fmt.Sprintf("%dms", int64(milliseconds))
			if milliseconds <= float64(math.MaxInt64/int64(time.Millisecond)) {
				label = domain.ShortDuration(time.Duration(milliseconds) * time.Millisecond)
			}
			s.step(domain.StepWait, label, "wait", helperArguments{Milliseconds: json.Number(fmt.Sprintf("%d", int64(milliseconds)))})
		},
	} {
		if err := api.Set(name, value); err != nil {
			return err
		}
	}
	for name, methods := range map[string]map[string]any{
		"host": {"exec": func(command goja.Value) string {
			s.effect()
			return s.command(domain.StepHost, "host", s.text(command))
		}},
		"device": {"shell": func(command goja.Value) string {
			s.effect()
			return s.command(domain.StepShell, "shell", s.text(command))
		}},
		"app": {"open": func() { s.step(domain.StepApp, "open", "openApp", helperArguments{}) }},
	} {
		object := s.vm.NewObject()
		for method, value := range methods {
			if err := object.Set(method, value); err != nil {
				return err
			}
		}
		property := "package"
		if name == "device" {
			property = "serial"
		}
		if name != "host" {
			key := property
			getter := s.vm.ToValue(func() goja.Value {
				s.effect()
				if key == "serial" {
					return s.vm.ToValue(s.invocation.Target().Serial)
				}
				return s.vm.ToValue(s.invocation.Target().Package)
			})
			if err := object.DefineAccessorProperty(property, getter, goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_TRUE); err != nil {
				return err
			}
		}
		if err := api.Set(name, object); err != nil {
			return err
		}
	}
	env := s.vm.NewDynamicObject(&environment{session: s})
	if err := api.Set("env", env); err != nil {
		return err
	}
	if err := s.vm.Set("__quack", api); err != nil {
		return err
	}
	_, err := s.vm.RunString(`
  (() => {
   class QuackError extends Error {
    constructor(message, options = {}) {
     super(message); this.name = 'QuackError';
     this.code = options.code === undefined ? 'recipe_failed' : options.code;
     if ('data' in options) this.data = options.data;
    }
   }
   __quack.QuackError = QuackError;
   __quack.fail = (message, options) => { throw new QuackError(message, options) };
   Object.defineProperty(globalThis, 'Promise', {get() {throw new TypeError('Promise is unsupported; recipes must run synchronously')}});
  })()
 `)
	if err != nil {
		return err
	}
	// Fail must obey the same initialization and terminal-effect rules as helpers.
	fail, _ := goja.AssertFunction(api.Get("fail"))
	if err := api.Set("fail", func(call goja.FunctionCall) goja.Value {
		s.effect()
		message := s.vm.ToValue(s.text(call.Argument(0)))
		value, err := fail(call.This, message, call.Argument(1))
		if err != nil {
			panic(err)
		}
		return value
	}); err != nil {
		return err
	}
	console := s.vm.NewObject()
	if err := console.Set("log", func(call goja.FunctionCall) goja.Value {
		s.effect()
		words := make([]string, len(call.Arguments))
		for i, arg := range call.Arguments {
			words[i] = s.text(arg)
		}
		s.perform("log", helperArguments{Message: strings.Join(words, " ")})
		return goja.Undefined()
	}); err != nil {
		return err
	}
	return s.vm.Set("console", console)
}

func (s *executionSession) position() (string, int, int) {
	for _, frame := range s.vm.CaptureCallStack(0, nil) {
		at := frame.Position()
		if at.Filename == "" {
			continue
		}
		file := at.Filename
		if location, err := url.Parse(file); err == nil && location.Scheme == "file" {
			file = location.Path
		}
		if !filepath.IsAbs(file) {
			file = filepath.Join(filepath.Dir(s.module), file)
		}
		if canonical, err := filepath.EvalSymlinks(file); err == nil {
			file = canonical
		}
		return filepath.Clean(file), at.Line, at.Column
	}
	return s.module, 1, 1
}

func (s *executionSession) register(call goja.FunctionCall) goja.Value {
	if s.active {
		panic(s.vm.NewTypeError("recipes must be registered during module initialization"))
	}
	file, line, column := s.position()
	failure := func(err error) {
		s.initializationError = &Diagnostic{File: file, Line: line, Column: column, Message: "invalid recipe declaration", Cause: err}
		panic(s.vm.NewTypeError(s.initializationError.Error()))
	}
	value := call.Argument(0)
	if goja.IsNull(value) || goja.IsUndefined(value) {
		failure(errors.New("recipe requires a definition"))
	}
	object := value.ToObject(s.vm)
	handler, ok := goja.AssertFunction(object.Get("run"))
	if !ok {
		failure(errors.New("run must be a synchronous function"))
	}
	meta := s.vm.NewObject()
	for _, key := range object.Keys() {
		if key != "run" {
			if err := meta.Set(key, object.Get(key)); err != nil {
				failure(err)
			}
		}
	}
	raw, err := stringifyJSON(s.vm, meta)
	if err != nil {
		failure(err)
	}
	var declaration struct {
		ID          string                     `json:"id"`
		Description string                     `json:"description"`
		Params      map[string]json.RawMessage `json:"params"`
	}
	if err := decodeExact(raw, &declaration); err != nil {
		failure(err)
	}
	// Null metadata is not an omitted declaration field.
	metadataDecoder := json.NewDecoder(bytes.NewReader(raw))
	for {
		token, err := metadataDecoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			failure(err)
		}
		if token == nil {
			failure(errors.New("recipe metadata cannot contain null"))
		}
	}
	id, err := domain.NewCapabilityID(domain.RecipeKind, declaration.ID)
	if err != nil {
		failure(err)
	}
	parameters := []domain.Parameter{}
	if params := object.Get("params"); params != nil && !goja.IsUndefined(params) {
		for _, name := range params.ToObject(s.vm).Keys() {
			var spec struct {
				Type        string          `json:"type"`
				Description string          `json:"description"`
				Required    bool            `json:"required"`
				Env         string          `json:"env"`
				Choices     []string        `json:"choices"`
				Hints       []string        `json:"hints"`
				Default     json.RawMessage `json:"default"`
			}
			if err := decodeExact(declaration.Params[name], &spec); err != nil {
				failure(err)
			}
			kind := domain.Kind(spec.Type)
			if spec.Type == "boolean" {
				kind = domain.BoolKind
			}
			if kind == domain.IntKind || kind == domain.LongKind || kind == domain.DoubleKind {
				failure(errors.New("recipe numeric parameters use number or bigint"))
			}
			definition := domain.ParameterSpec{
				Name:        name,
				Kind:        kind,
				Description: spec.Description,
				Required:    spec.Required,
				Environment: spec.Env,
				Choices:     spec.Choices,
				Hints:       spec.Hints,
			}
			parameter, err := domain.NewParameter(definition)
			if err != nil {
				failure(err)
			}
			if len(spec.Default) > 0 {
				defaultValue := params.ToObject(s.vm).Get(name).ToObject(s.vm).Get("default")
				input, err := literalArgument(defaultValue)
				if number, ok := defaultValue.Export().(int64); ok {
					input = float64(number)
				}
				if err != nil {
					failure(err)
				}
				resolved, problems := domain.ResolveArguments(
					[]domain.Parameter{parameter},
					map[string]domain.Input{name: domain.LiteralInput(input)},
					domain.ArgumentContext{},
				)
				if len(problems) > 0 {
					failure(fmt.Errorf("invalid default for parameter %q: %w", name, problems[0]))
				}
				definition.Default = resolved[name].Value
				parameter, err = domain.NewParameter(definition)
				if err != nil {
					failure(err)
				}
			}
			parameters = append(parameters, parameter)
		}
	}
	capability, err := domain.NewCapability(domain.CapabilitySpec{
		ID:          id,
		Description: declaration.Description,
		Parameters:  parameters,
		Source:      fmt.Sprintf("%s:%d:%d", file, line, column),
	})
	if err != nil {
		failure(err)
	}
	if !s.selected[file] {
		return goja.Undefined()
	}
	key := fmt.Sprintf("%s:%d:%d:%s", file, line, column, declaration.ID)
	if module, exists := s.registered[key]; exists && module != s.module {
		return goja.Undefined()
	}
	if previous, exists := s.recipes[declaration.ID]; exists {
		failure(fmt.Errorf("recipe %q declared in both %s and %s", declaration.ID, previous.capability.Source(), capability.Source()))
	}
	s.registered[key] = s.module
	s.recipes[declaration.ID] = registeredRecipe{capability: capability, run: handler}
	s.order = append(s.order, declaration.ID)
	return goja.Undefined()
}

func (s *executionSession) effect() {
	if !s.active {
		s.initializationError = &Diagnostic{File: s.module, Message: "Quack helpers cannot be used during module initialization"}
		panic(s.vm.NewTypeError(s.initializationError.Error()))
	}
	if s.fatal != nil {
		s.vm.Interrupt(s.fatal)
		panic(s.vm.NewTypeError("recipe execution has stopped"))
	}
	if err := s.ctx.Err(); err != nil {
		s.vm.Interrupt(err)
		panic(s.vm.NewTypeError(err.Error()))
	}
}

func (s *executionSession) perform(name string, args helperArguments) goja.Value {
	s.effect()
	outcome := s.helper(s.ctx, s.invocation, name, args, s.onEvent)
	s.accept(outcome)
	value, err := parseJSON(s.vm, outcome.Data)
	if err != nil {
		panic(s.vm.NewTypeError(err.Error()))
	}
	return value
}

func (s *executionSession) accept(outcome domain.Outcome) {
	s.remote = mergeRemote(s.remote, outcome.Remote)
	if outcome.Status == domain.RunCanceled || outcome.Status == domain.RunDeliveryFailed {
		s.fatal = &outcome
		s.vm.Interrupt(s.fatal)
	}
	if outcome.Status != domain.RunOK {
		panic(s.outcomeError(outcome))
	}
}

// step runs a helper as a numbered step and throws its failure.
func (s *executionSession) step(kind domain.StepKind, label string, name string, args helperArguments) {
	s.effect()
	id, started := s.beginStep(kind, label)
	outcome := s.helper(s.ctx, s.invocation, name, args, s.onEvent)
	if failure := s.finishStep(id, started, outcome, nil); failure != nil {
		panic(failure)
	}
}

// beginStep numbers and reports a step. A delivery failure stops the recipe.
func (s *executionSession) beginStep(kind domain.StepKind, label string) (domain.StepID, time.Time) {
	s.steps++
	if err := s.onEvent(domain.StepStarted{Step: s.steps, Kind: kind, Label: label}); err != nil {
		s.accept(s.emissionFailure(err))
	}
	return s.steps, time.Now()
}

// finishStep reports how a step ended, applies its outcome to the session, and
// returns the error to throw, or nil when the step succeeded. A failed step's
// error is remembered so Execute can tell when it escapes the recipe. Command
// is the nonzero exit of a shell or host command.
func (s *executionSession) finishStep(
	id domain.StepID,
	started time.Time,
	outcome domain.Outcome,
	command *domain.CommandResult,
) *goja.Object {
	finished := domain.StepFinished{Step: id, Duration: time.Since(started)}
	switch outcome.Status {
	case domain.RunOK:
		finished.Status = domain.StepOK
		finished.Message = outcome.Message
		finished.Data = slices.Clone(outcome.Data)
	case domain.RunCanceled, domain.RunDeliveryFailed:
		finished.Status = domain.StepCanceled
	default:
		finished.Status = domain.StepFailed
		finished.Code = outcome.Code
		if finished.Code == "" {
			finished.Code = "recipe_failed"
		}
		finished.Message = outcome.Message
		finished.Command = command
	}
	s.remote = mergeRemote(s.remote, outcome.Remote)
	// A canceled step's finish is best effort: the stream may already be broken.
	if err := s.onEvent(finished); err != nil && finished.Status != domain.StepCanceled {
		outcome = s.emissionFailure(err)
	}
	if outcome.Status == domain.RunCanceled || outcome.Status == domain.RunDeliveryFailed {
		s.fatal = &outcome
		s.vm.Interrupt(s.fatal)
	}
	if outcome.Status == domain.RunOK {
		return nil
	}
	failure := s.outcomeError(outcome)
	if finished.Status == domain.StepFailed {
		s.failures[failure] = id
	}
	return failure
}

// emissionFailure classifies a step event the runner refused. The runner refuses
// events after cancellation, which must stay a cancellation.
func (s *executionSession) emissionFailure(err error) domain.Outcome {
	if canceled := s.ctx.Err(); canceled != nil {
		return domain.Outcome{Status: domain.RunCanceled, Remote: domain.RemoteNotSent, Message: canceled.Error(), Cause: canceled}
	}
	return deliveryFailure(err)
}

func deliveryFailure(err error) domain.Outcome {
	return domain.Outcome{
		Status:  domain.RunDeliveryFailed,
		Remote:  domain.RemoteNotSent,
		Message: err.Error(),
		Cause:   err,
	}
}

func (s *executionSession) outcomeError(outcome domain.Outcome) *goja.Object {
	options := s.vm.NewObject()
	code := outcome.Code
	if code == "" {
		code = "recipe_failed"
	}
	_ = options.Set("code", code)
	if outcome.Data != nil {
		value, err := parseJSON(s.vm, outcome.Data)
		if err == nil {
			_ = options.Set("data", value)
		}
	}
	constructor := s.vm.Get("__quack").ToObject(s.vm).Get("QuackError")
	value, err := s.vm.New(constructor, s.vm.ToValue(outcome.Message), options)
	if err != nil {
		return s.vm.NewTypeError(err.Error())
	}
	return value
}

func (s *executionSession) runAction(id string, args goja.Value) goja.Value {
	s.effect()
	identity, err := domain.NewCapabilityID(domain.ActionKind, id)
	inputs := map[string]domain.Input{}
	labels := map[string]string{}
	if err == nil && args != nil && !goja.IsUndefined(args) {
		if goja.IsNull(args) {
			panic(s.vm.NewTypeError("action arguments must be an object"))
		}
		object, ok := args.(*goja.Object)
		if !ok || object.ClassName() != "Object" {
			panic(s.vm.NewTypeError("action arguments must be an object"))
		}
		for _, name := range object.Keys() {
			encoded, problem := stringifyJSON(s.vm, object.Get(name))
			if problem != nil {
				err = problem
				break
			}
			value, problem := literalArgument(object.Get(name))
			if problem != nil {
				err = problem
				break
			}
			inputs[name] = domain.LiteralInput(value)
			text, isText := value.(string)
			if !isText {
				text = string(encoded)
			}
			labels[name] = text
		}
	}
	if err != nil {
		// The call never starts, but the recipe can catch this failure, so it is still a step.
		step, started := s.beginStep(domain.StepAction, s.mask(id))
		panic(s.finishStep(step, started, domain.Outcome{Status: domain.RunError, Code: "preparation_failed", Message: err.Error()}, nil))
	}
	words := []string{id}
	for _, name := range slices.Sorted(maps.Keys(labels)) {
		words = append(words, name+"="+labels[name])
	}
	step, started := s.beginStep(domain.StepAction, s.mask(strings.Join(words, " ")))
	response, err := s.call(s.ctx, identity, inputs)
	outcome := response.Outcome
	logs := response.Logs
	if err != nil {
		outcome = domain.Outcome{Status: domain.RunError, Code: "preparation_failed", Message: err.Error()}
	}
	if failure := s.finishStep(step, started, outcome, nil); failure != nil {
		panic(failure)
	}
	result := s.vm.NewObject()
	_ = result.Set("message", outcome.Message)
	if outcome.Data != nil {
		value, err := parseJSON(s.vm, outcome.Data)
		if err != nil {
			panic(s.vm.NewTypeError(err.Error()))
		}
		_ = result.Set("data", value)
	}
	logValues := make([]any, 0, len(logs))
	for _, log := range logs {
		entry := s.vm.NewObject()
		_ = entry.Set("message", log.Message)
		if log.Data != nil {
			value, err := parseJSON(s.vm, log.Data)
			if err != nil {
				panic(s.vm.NewTypeError(err.Error()))
			}
			_ = entry.Set("data", value)
		}
		logValues = append(logValues, entry)
	}
	_ = result.Set("logs", s.vm.NewArray(logValues...))
	return result
}

// command runs a shell or host command as a step. The step spans the exit-code
// check, so a nonzero exit fails the step with the masked command output.
func (s *executionSession) command(kind domain.StepKind, name string, text string) string {
	id, started := s.beginStep(kind, s.mask(text))
	outcome := s.helper(s.ctx, s.invocation, name, helperArguments{Text: text}, s.onEvent)
	// Command output reaches the recipe unmasked, and the step only as masked Command.
	output := outcome.Data
	outcome.Data = nil
	var result domain.CommandResult
	var exited *domain.CommandResult
	if outcome.Status == domain.RunOK {
		if err := json.Unmarshal(output, &result); err != nil {
			panic(s.vm.NewTypeError(err.Error()))
		}
		if result.ExitCode != 0 {
			exited = &domain.CommandResult{ExitCode: result.ExitCode, Stdout: s.mask(result.Stdout), Stderr: s.mask(result.Stderr)}
			outcome = domain.Outcome{
				Status:  domain.RunError,
				Code:    "command_failed",
				Message: fmt.Sprintf("command exited with status %d", result.ExitCode),
			}
		}
	}
	if failure := s.finishStep(id, started, outcome, exited); failure != nil {
		if exited != nil {
			value, err := parseJSON(s.vm, output)
			if err != nil {
				panic(s.vm.NewTypeError(err.Error()))
			}
			_ = failure.Set("data", value)
			for _, key := range []string{"exitCode", "stdout", "stderr"} {
				_ = failure.Set(key, value.ToObject(s.vm).Get(key))
			}
		}
		panic(failure)
	}
	return result.Stdout
}

// Execute runs exactly one registered handler using prepared arguments.
// Action callbacks and logs are synchronous. Cancellation and output delivery
// failures remain terminal even if authored code attempts to recover.
func (s *executionSession) Execute(
	ctx context.Context,
	invocation domain.PreparedInvocation,
	call runner.ActionCall,
	onEvent func(event domain.Event) error,
) (domain.Outcome, *runner.ExecutionFailure) {
	if s.closed || s.active || !invocation.Valid() || invocation.Capability().ID().Kind() != domain.RecipeKind {
		return domain.Outcome{}, &runner.ExecutionFailure{
			Cause:  errors.New("recipe execution requires an unused session and prepared recipe invocation"),
			Remote: s.remote,
		}
	}
	handler, ok := s.recipes[invocation.Capability().ID().Name()]
	if !ok {
		return domain.Outcome{}, &runner.ExecutionFailure{Cause: errors.New("prepared recipe is not registered"), Remote: s.remote}
	}
	s.active = true
	s.ctx = ctx
	s.invocation = invocation
	s.call = call
	s.onEvent = onEvent
	if s.onEvent == nil {
		s.onEvent = func(domain.Event) error { return nil }
	}
	s.rememberArguments(invocation)
	stop := context.AfterFunc(ctx, func() { s.vm.Interrupt(ctx.Err()) })
	defer stop()
	args := s.vm.NewObject()
	// Argument names must not resolve inherited values or prototype setters.
	_ = args.SetPrototype(nil)
	for name, arg := range invocation.Arguments() {
		if arg.Value.Present() {
			_ = args.Set(name, preparedValue(s.vm, arg.Value))
		}
	}
	returned, err := handler.run(goja.Undefined(), args)
	if s.fatal != nil {
		outcome := *s.fatal
		outcome.Remote = s.remote
		return outcome, nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return domain.Outcome{}, &runner.ExecutionFailure{Cause: ctx.Err(), Remote: s.remote}
		}
		outcome := domain.Outcome{Status: domain.RunError, Code: "recipe_failed", Remote: s.remote, Message: "recipe failed", Cause: err}
		inspection := s.vm.Try(func() {
			outcome.Message = err.Error()
			var exception *goja.Exception
			if errors.As(err, &exception) {
				value, ok := exception.Value().(*goja.Object)
				if !ok {
					return
				}
				outcome.Step = s.failures[value]
				if name := value.Get("name"); name != nil && name.String() == "QuackError" {
					outcome.Message = s.text(value.Get("message"))
					if code := value.Get("code"); code != nil && !goja.IsUndefined(code) {
						outcome.Code = code.String()
					}
					if data := value.Get("data"); data != nil && !goja.IsUndefined(data) {
						var encodeErr error
						outcome.Data, encodeErr = stringifyJSON(s.vm, data)
						if encodeErr != nil {
							outcome.Code = "recipe_failed"
							outcome.Message = encodeErr.Error()
							outcome.Data = nil
						}
					}
				}
			}
		})
		if inspection != nil {
			outcome.Code = "recipe_failed"
			outcome.Message = "recipe threw an unreadable error"
			outcome.Data = nil
		}
		return outcome, nil
	}
	data, err := stringifyJSON(s.vm, returned)
	if s.fatal != nil {
		outcome := *s.fatal
		outcome.Remote = s.remote
		return outcome, nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return domain.Outcome{}, &runner.ExecutionFailure{Cause: ctx.Err(), Remote: s.remote}
		}
		return domain.Outcome{Status: domain.RunError, Remote: s.remote, Code: "recipe_failed", Message: err.Error(), Cause: err}, nil
	}
	return domain.Outcome{Status: domain.RunOK, Remote: s.remote, Data: data}, nil
}

// Close releases the runtime after execution. It does not own external processes.
// Host command helpers join their own process cleanup before returning.
func (s *executionSession) Close() error { s.closed = true; return nil }

func decodeExact(raw []byte, destination any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	return decoder.Decode(destination)
}

func preparedValue(vm *goja.Runtime, value domain.Value) goja.Value {
	switch value.Kind() {
	case domain.StringKind:
		v, _ := value.AsString()
		return vm.ToValue(v)
	case domain.IntKind:
		v, _ := value.AsInt()
		return vm.ToValue(v)
	case domain.LongKind:
		v, _ := value.AsLong()
		return vm.ToValue(v)
	case domain.DoubleKind:
		v, _ := value.AsDouble()
		return vm.ToValue(v)
	case domain.NumberKind:
		v, _ := value.AsNumber()
		return vm.ToValue(v)
	case domain.BigIntKind:
		v, _ := value.AsBigInt()
		return vm.ToValue(v)
	case domain.BoolKind:
		v, _ := value.AsBool()
		return vm.ToValue(v)
	case domain.StringListKind:
		v, _ := value.AsStringList()
		items := make([]any, len(v))
		for i, item := range v {
			items[i] = item
		}
		return vm.NewArray(items...)
	}
	return goja.Undefined()
}

func mergeRemote(left domain.RemoteState, right domain.RemoteState) domain.RemoteState {
	if left == domain.RemoteUnknown || right == domain.RemoteUnknown {
		return domain.RemoteUnknown
	}
	if left == domain.RemoteReplied || right == domain.RemoteReplied {
		return domain.RemoteReplied
	}
	return domain.RemoteNotSent
}

type environment struct {
	session *executionSession
}

func (e *environment) Get(key string) goja.Value {
	value := e.session.perform("env", helperArguments{Name: key})
	if goja.IsUndefined(value) {
		return nil
	}
	return value
}
func (e *environment) Set(key string, value goja.Value) bool { return false }
func (e *environment) Has(key string) bool {
	e.session.effect()
	_, ok := e.session.facts.Environment[key]
	return ok
}
func (e *environment) Delete(key string) bool { return false }
func (e *environment) Keys() []string {
	e.session.effect()
	keys := []string{}
	for key := range e.session.facts.Environment {
		keys = append(keys, key)
	}
	return keys
}

func literalArgument(value goja.Value) (any, error) {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return nil, errors.New("parameter values cannot be null or undefined")
	}
	exported := value.Export()
	switch v := exported.(type) {
	case *big.Int:
		return v, nil
	case int64:
		return json.Number(strconv.FormatInt(v, 10)), nil
	case float64:
		return v, nil
	case string:
		return v, nil
	case bool:
		return v, nil
	case []any:
		return v, nil
	default:
		return nil, errors.New("unsupported action or default argument")
	}
}

func (s *executionSession) text(value goja.Value) string {
	text := value.ToString()
	if _, err := stringifyJSON(s.vm, text); err != nil {
		panic(s.vm.NewTypeError("text must contain valid Unicode"))
	}
	return text.String()
}
