// Package runner prepares and runs domain invocations through Runner.
// CatalogClient supplies discovery and catalog access; Executor supplies transport
// effects. Runner owns preparation and terminal outcome policy, while
// executors release their transport resources before returning.
package runner

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
)

// Runner prepares invocations and runs them with shared lifecycle policy.
// Select, Describe, and Prepare require Catalog but do not use Executor.
// Run requires Executor for actions, including actions called by recipes.
// Recipe execution uses the program and platform captured during preparation.
type Runner struct {
	// Catalog supplies device discovery and app capability definitions.
	Catalog CatalogClient
	// Executor executes prepared actions and releases their transport resources.
	Executor Executor
	// Platform supplies recipe app opening and device shell effects.
	Platform PlatformClient
	// DeviceFallback supplies the platform adapter's default serial and provenance.
	DeviceFallback domain.DeviceFilter
	// TargetVariables translates a selected target into expansion variables.
	// A nil function supplies no target variables.
	TargetVariables func(target domain.Target) map[string]string
	// LocalCatalog validates configuration and discovers local capabilities before app catalog I/O.
	// Explicit action inspection and preparation skip it. A nil function supplies no local capabilities.
	LocalCatalog func(ctx context.Context, target domain.Target) (LocalCapabilities, error)
}

// Select discovers a target using explicit serial before DeviceFallback.
func (a Runner) Select(ctx context.Context, serial string, pkg string) (domain.Target, error) {
	devices, err := a.Catalog.Discover(ctx)
	if err != nil {
		return domain.Target{}, err
	}
	return domain.SelectTargetWithFallback(devices, serial, pkg, a.DeviceFallback)
}

// Description contains the selected app's capabilities and advertised version.
// AppVersion is empty when the app advertises no version. The catalog may
// include local recipes added by Runner.Describe.
type Description struct {
	Catalog    domain.Catalog
	AppVersion string
}

// Describe loads LocalCatalog before describing app capabilities. A local failure
// prevents app catalog I/O. Definitions retain app order followed by local order;
// duplicate identities fail through shared catalog validation. AppVersion comes
// from the app, independently of local recipes. Failure returns an empty description.
func (a Runner) Describe(ctx context.Context, target domain.Target) (Description, error) {
	description, _, err := a.describe(ctx, target, "")
	return description, err
}

// DescribeActions describes app actions without loading local configuration or recipes.
// AppVersion comes from the app. Failure returns an empty description.
func (a Runner) DescribeActions(ctx context.Context, target domain.Target) (Description, error) {
	description, _, err := a.describe(ctx, target, domain.ActionKind)
	return description, err
}

func (a Runner) describe(ctx context.Context, target domain.Target, kind domain.CapabilityKind) (Description, LocalCapabilities, error) {
	var local LocalCapabilities
	if kind != domain.ActionKind && a.LocalCatalog != nil {
		var err error
		local, err = a.LocalCatalog(ctx, target)
		if err != nil {
			return Description{}, LocalCapabilities{}, err
		}
	}
	app, err := a.Catalog.Describe(ctx, target)
	if err != nil {
		return Description{}, LocalCapabilities{}, err
	}
	catalog, err := domain.NewCatalog(append(app.Catalog.All(), local.Catalog.All()...))
	if err != nil {
		return Description{}, LocalCapabilities{}, err
	}
	return Description{Catalog: catalog, AppVersion: app.AppVersion}, local, nil
}

// LocalCapabilities contains local definitions and their executable program.
type LocalCapabilities struct {
	Catalog domain.Catalog
	Recipes RecipeProgram
	// Cwd is the selected project root or the caller working directory.
	Cwd string
}

// RecipeProgram starts an isolated session for one root run.
type RecipeProgram interface {
	// Start creates a session owned by the caller. The caller must Close it after
	// all Execute calls finish. Implementations must copy retained environment maps.
	Start(ctx context.Context, environment RecipeEnvironment) (RecipeSession, error)
}

// ActionResult contains an action's terminal outcome, ordered logs, and the strings its
// arguments took from the environment.
// Logs and their data belong to the caller and do not share data with the event subscriber.
type ActionResult struct {
	Outcome            domain.Outcome
	Logs               []domain.Log
	EnvironmentStrings []string
}

// ActionCall prepares and executes an action against the root invocation's snapshot.
// Preparation failures return an error. Execution failures return a terminal outcome.
// Action logs reach the root event subscriber and must not be emitted again by the recipe.
type ActionCall func(ctx context.Context, id domain.CapabilityID, inputs map[string]domain.Input) (ActionResult, error)

// RecipeSession executes one recipe run. Its call callback accepts actions only.
// The runner closes the session before returning the outcome.
type RecipeSession interface {
	// Execute invokes a recipe and synchronously calls call for actions
	// and onEvent for recipe logs and steps. Action logs are delivered by call and
	// must not be emitted again through onEvent. Calls are sequential. Cancellation
	// and event-delivery failure remain terminal even if recipe code catches them.
	Execute(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		call ActionCall,
		onEvent func(event domain.Event) error,
	) (domain.Outcome, *ExecutionFailure)

	// Close releases the session's local resources and joins its child execution.
	// The runner calls Close after Execute returns.
	Close() error
}

// PreparedInvocation binds validated input to the catalog and environment used
// during preparation. Its zero value cannot execute.
type PreparedInvocation struct {
	invocation domain.PreparedInvocation
	scope      *preparationScope
}

type preparationScope struct {
	catalog   domain.Catalog
	arguments domain.ArgumentContext
	recipes   RecipeProgram
	facts     RecipeEnvironment
}

// Invocation returns the validated domain value.
func (p PreparedInvocation) Invocation() domain.PreparedInvocation {
	return p.invocation
}

// Valid reports whether preparation succeeded.
func (p PreparedInvocation) Valid() bool {
	return p.scope != nil && p.invocation.Valid()
}

// Prepare selects a target and resolves capability arguments. It retains the
// catalog, copies of environment and target variables, the recipe program, and
// local working directory for child calls without rediscovery. Explicit actions
// use only the app catalog and do not load local configuration or recipes.
func (a Runner) Prepare(ctx context.Context, request domain.Invocation, environment map[string]string) (PreparedInvocation, error) {
	kind := request.Kind
	if kind == "" {
		kind = domain.RecipeKind
	}
	if _, err := domain.NewCapabilityID(kind, request.Name); err != nil {
		return PreparedInvocation{}, err
	}
	target, err := a.Select(ctx, request.Serial, request.Package)
	if err != nil {
		return PreparedInvocation{}, err
	}
	description, local, err := a.describe(ctx, target, request.Kind)
	if err != nil {
		return PreparedInvocation{}, err
	}
	capability, err := description.Catalog.Lookup(request.Name, request.Kind)
	if err != nil {
		return PreparedInvocation{}, &LookupError{
			Target: target,
			Cause:  err.(*domain.CatalogError),
		}
	}
	arguments := domain.ArgumentContext{
		Environment: maps.Clone(environment),
	}
	if a.TargetVariables != nil {
		arguments.TargetVariables = maps.Clone(a.TargetVariables(target))
	}
	invocation, err := domain.NewPreparedInvocation(target, capability, request.Inputs, arguments)
	if err != nil {
		return PreparedInvocation{}, err
	}
	return PreparedInvocation{
		invocation: invocation,
		scope: &preparationScope{
			catalog:   description.Catalog,
			arguments: arguments,
			recipes:   local.Recipes,
			facts: RecipeEnvironment{
				Environment:     maps.Clone(environment),
				Cwd:             local.Cwd,
				Platform:        a.Platform,
				TargetVariables: maps.Clone(arguments.TargetVariables),
			},
		},
	}, nil
}

// LookupError identifies the target whose catalog rejected a capability lookup.
type LookupError struct {
	Target domain.Target
	Cause  *domain.CatalogError
}

// Error describes the target and catalog lookup problem.
func (e *LookupError) Error() string {
	return fmt.Sprintf("device %q app %q: %v", e.Target.Serial, e.Target.Package, e.Cause)
}

// Unwrap returns the catalog lookup problem.
func (e *LookupError) Unwrap() error {
	return e.Cause
}

// CatalogClient discovers devices and describes the capabilities on a target.
// Preparation uses this interface without requiring execution support.
type CatalogClient interface {
	// Discover returns device states and the apps discovered on ready devices.
	Discover(ctx context.Context) ([]domain.Device, error)

	// Describe returns the target app's validated catalog and advertised version.
	Describe(ctx context.Context, target domain.Target) (Description, error)
}

// Executor exchanges one valid prepared action invocation with its target.
// Runner.Run applies validation and terminal outcome policy around it.
//
// Execute returns an app reply with status domain.RunOK or domain.RunError and
// domain.RequestAnswered, or a zero domain.Outcome and a nonnil ExecutionFailure.
// It never selects a local terminal status. It invokes onLog synchronously in
// order, stops at its first error, and delivers nothing after an app reply or
// failure. A nil onLog discards logs. The callback must return before Execute
// can return.
//
// The executor owns its connections, cancellation watchers, and child work. It
// interrupts local I/O on context cancellation and completes local cleanup before
// returning. It preserves accepted replies across cancellation during cleanup.
// Failure causes retain adapter context; Runner.Run retains the original
// callback error. Implementations may assume invocation is valid.
type Executor interface {
	Execute(ctx context.Context, invocation domain.PreparedInvocation, onLog func(log domain.Log) error) (domain.Outcome, *ExecutionFailure)
}

// ExecutionFailure records a local action exchange or recipe runtime failure.
// Cause must be nonnil. For an action, Request is domain.RequestNotSent before
// any request write attempt and domain.RequestUnanswered afterwards. For a recipe,
// Request aggregates its child action requests. Disconnected reports a peer
// close or reset, independently of caller cancellation. Its zero value is invalid.
// A nil pointer denotes an accepted terminal outcome.
type ExecutionFailure struct {
	Cause        error
	Request      domain.RequestState
	Disconnected bool
}

// ErrUnprepared reports an attempt to execute a zero PreparedInvocation.
var ErrUnprepared = errors.New("invocation has not been prepared")

// Run executes a prepared invocation and returns one terminal domain.Outcome after
// action and recipe resources are released. An invalid invocation returns
// ErrUnprepared without invoking the executor, even when ctx is canceled.
// Every valid invocation returns a domain.Outcome and a nil error.
//
// Recipe action calls use the prepared catalog, target, and argument context.
// Each recipe run owns one session. Calls to recipes are rejected.
// A session-close error replaces an otherwise successful outcome.
//
// A canceled context prevents execution. During execution, an accepted app reply
// or callback error survives cancellation during cleanup. Otherwise cancellation
// takes precedence over disconnect and transport failure. The request state is
// retained independently of the terminal status.
//
// Events arrive synchronously in order before the outcome: action logs, recipe
// logs, and recipe steps. A nil onEvent discards events. A callback error stops
// delivery with domain.RunDeliveryFailed. After cancellation only a started
// step's domain.StepFinished is delivered. The caller owns ctx and the callback,
// which must return and cancel its own blocking work.
func (a Runner) Run(ctx context.Context, prepared PreparedInvocation, onEvent func(event domain.Event) error) (domain.Outcome, error) {
	if !prepared.Valid() {
		return domain.Outcome{}, ErrUnprepared
	}
	var session RecipeSession
	var deliveryError error
	var stopped *domain.Outcome
	emit := func(event domain.Event) error {
		if deliveryError != nil {
			return deliveryError
		}
		if err := ctx.Err(); err != nil {
			// A started step still reports its finish, without replacing the canceled outcome.
			if finished, ok := event.(domain.StepFinished); ok && onEvent != nil {
				_ = onEvent(finished)
			}
			return err
		}
		if onEvent != nil {
			deliveryError = onEvent(event)
			if deliveryError != nil {
				outcome := domain.Outcome{
					Status:  domain.RunDeliveryFailed,
					Request: domain.RequestNotSent,
					Message: deliveryError.Error(),
					Cause:   deliveryError,
				}
				stopped = &outcome
			}
		}
		return deliveryError
	}
	finish := func(callContext context.Context, reply domain.Outcome, failure *ExecutionFailure) domain.Outcome {
		outcome := reply
		if failure != nil {
			outcome = terminalOutcome(callContext, failure, deliveryError)
		}
		if deliveryError != nil {
			outcome = domain.Outcome{
				Status:  domain.RunDeliveryFailed,
				Request: outcome.Request,
				Message: deliveryError.Error(),
				Cause:   deliveryError,
			}
		}
		if stopped != nil {
			// A recipe cannot recover from canceled work or failed output delivery.
			prior := *stopped
			prior.Request = outcome.Request
			outcome = prior
		}
		if outcome.Status == domain.RunCanceled || outcome.Status == domain.RunDeliveryFailed {
			copy := outcome
			stopped = &copy
		}
		return outcome
	}
	executeAction := func(
		callContext context.Context,
		invocation domain.PreparedInvocation,
		onActionLog func(log domain.Log) error,
	) domain.Outcome {
		if stopped != nil {
			return *stopped
		}
		if err := callContext.Err(); err != nil {
			return finish(callContext, domain.Outcome{}, &ExecutionFailure{Cause: err, Request: domain.RequestNotSent})
		}
		reply, failure := a.Executor.Execute(callContext, invocation, onActionLog)
		return finish(callContext, reply, failure)
	}
	var outcome domain.Outcome
	if err := ctx.Err(); err != nil {
		outcome = finish(ctx, domain.Outcome{}, &ExecutionFailure{Cause: err, Request: domain.RequestNotSent})
	} else if prepared.invocation.Capability().ID().Kind() == domain.ActionKind {
		outcome = executeAction(ctx, prepared.invocation, func(entry domain.Log) error { return emit(entry) })
	} else if prepared.scope.recipes == nil {
		outcome = domain.Outcome{Status: domain.RunError, Request: domain.RequestNotSent,
			Code: "recipe_failed", Message: "recipe program is unavailable"}
	} else {
		var startErr error
		session, startErr = prepared.scope.recipes.Start(ctx, prepared.scope.facts)
		if startErr != nil {
			outcome = finish(ctx, domain.Outcome{}, &ExecutionFailure{Cause: startErr, Request: domain.RequestNotSent})
		} else {
			reply, failure := session.Execute(ctx, prepared.invocation, func(
				childContext context.Context,
				id domain.CapabilityID,
				inputs map[string]domain.Input,
			) (ActionResult, error) {
				if stopped != nil {
					return ActionResult{Outcome: *stopped}, nil
				}
				if id.Kind() != domain.ActionKind {
					return ActionResult{}, errors.New("recipes can invoke only actions")
				}
				capability, err := prepared.scope.catalog.Lookup(id.Name(), id.Kind())
				if err != nil {
					return ActionResult{}, &LookupError{Target: prepared.invocation.Target(), Cause: err.(*domain.CatalogError)}
				}
				child, err := domain.NewPreparedInvocation(prepared.invocation.Target(), capability, inputs, prepared.scope.arguments)
				if err != nil {
					return ActionResult{}, err
				}
				result := ActionResult{Logs: []domain.Log{}, EnvironmentStrings: child.EnvironmentStrings()}
				result.Outcome = executeAction(childContext, child, func(entry domain.Log) error {
					captured := entry
					captured.Data = slices.Clone(entry.Data)
					result.Logs = append(result.Logs, captured)
					return emit(entry)
				})
				return result, nil
			}, emit)
			outcome = finish(ctx, reply, failure)
		}
	}

	if session != nil {
		if closeErr := session.Close(); closeErr != nil && outcome.Status == domain.RunOK {
			outcome = domain.Outcome{
				Status:  domain.RunError,
				Request: outcome.Request,
				Message: closeErr.Error(),
				Cause:   closeErr,
			}
		}
	}
	return outcome, nil
}

func terminalOutcome(ctx context.Context, failure *ExecutionFailure, deliveryError error) domain.Outcome {
	cause := failure.Cause
	status := domain.RunTransportFailed
	if deliveryError != nil {
		status = domain.RunDeliveryFailed
		cause = deliveryError
	} else if err := ctx.Err(); err != nil {
		status = domain.RunCanceled
		if !errors.Is(cause, err) {
			cause = err
		}
	} else if failure.Disconnected {
		status = domain.RunDisconnected
	}
	return domain.Outcome{
		Status:  status,
		Request: failure.Request,
		Message: cause.Error(),
		Cause:   cause,
	}
}

// PlatformClient supplies selected-target effects for recipe helpers. Implementations
// close connections and join cancellation work before returning. Shell preserves
// remote command status separately from transport failure; cancellation cannot
// confirm remote cleanup.
type PlatformClient interface {
	// Open waits for a request to bring the target app to the foreground.
	// Cancellation does not undo a completed app start.
	Open(ctx context.Context, target domain.Target) error

	// Shell runs text in the selected device shell and returns separate output
	// streams and exit status. A nonzero command exit is not a transport error.
	Shell(ctx context.Context, target domain.Target, text string) (domain.CommandResult, error)
}

// RecipeEnvironment supplies immutable run facts and the platform adapter. Runner
// captures it during preparation. Programs must copy maps they retain. Empty Cwd
// makes host execution unavailable rather than using ambient process state.
type RecipeEnvironment struct {
	Environment     map[string]string
	TargetVariables map[string]string
	Cwd             string
	Platform        PlatformClient
}
