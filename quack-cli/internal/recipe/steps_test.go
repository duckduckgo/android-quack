package recipe_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func recordEvents(events *[]domain.Event) func(domain.Event) error {
	return func(event domain.Event) error {
		// Durations come from the real clock.
		if finished, ok := event.(domain.StepFinished); ok {
			finished.Duration = 0
			event = finished
		}
		*events = append(*events, event)
		return nil
	}
}

func stepRecipe(t *testing.T, body string, environment map[string]string) (runner.Runner, runner.PreparedInvocation) {
	t.Helper()
	platform := helperPlatform{shell: func(ctx context.Context, target domain.Target, text string) (domain.CommandResult, error) {
		return domain.CommandResult{ExitCode: 1, Stdout: "out " + text, Stderr: "no such file\n"}, nil
	}}
	app, prepared, _ := preparedHelpers(t, body, environment, platform)
	app.Executor = recipeAction(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		if err := onLog(domain.Log{Message: "progress", Data: json.RawMessage(`{"percent":50}`)}); err != nil {
			return domain.Outcome{}, &runner.ExecutionFailure{Cause: err}
		}
		number, _ := invocation.Arguments()["number"].Value.AsLong()
		return domain.Outcome{
			Status:  domain.RunOK,
			Request: domain.RequestAnswered,
			Message: "echoed",
			Data:    json.RawMessage(`{"number":` + strconv.FormatInt(number, 10) + `}`),
		}, nil
	})
	return app, prepared
}

func TestRecipeReportsEachStepIncludingCaughtFailures(t *testing.T) {
	app, prepared := stepRecipe(t, `import q from 'quack';q.recipe({id:'entry',run(){
  q.runAction('echo',{title:'Duck',number:7,tags:['a']})
  q.log('between')
  q.wait(2000)
  q.app.open()
  try{q.device.shell('cat missing')}catch(e){q.log('caught '+e.code)}
  return 'done'
 }})`, nil)
	var events []domain.Event

	outcome, err := app.Run(context.Background(), prepared, recordEvents(&events))

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assert.Zero(t, outcome.Step)
	assert.Equal(t, []domain.Event{
		domain.StepStarted{Step: 1, Kind: domain.StepAction, Label: `echo number=7 tags=["a"] title=Duck`},
		domain.Log{Message: "progress", Data: json.RawMessage(`{"percent":50}`)},
		domain.StepFinished{Step: 1, Status: domain.StepOK, Message: "echoed", Data: json.RawMessage(`{"number":7}`)},
		domain.Log{Message: "between"},
		domain.StepStarted{Step: 2, Kind: domain.StepWait, Label: "2s"},
		domain.StepFinished{Step: 2, Status: domain.StepOK},
		domain.StepStarted{Step: 3, Kind: domain.StepApp, Label: "open"},
		domain.StepFinished{Step: 3, Status: domain.StepOK},
		domain.StepStarted{Step: 4, Kind: domain.StepShell, Label: "cat missing"},
		domain.StepFinished{
			Step:    4,
			Status:  domain.StepFailed,
			Code:    "command_failed",
			Message: "command exited with status 1",
			Command: &domain.CommandResult{ExitCode: 1, Stdout: "out cat missing", Stderr: "no such file\n"},
		},
		domain.Log{Message: "caught command_failed"},
	}, events)
}

func TestRecipeReportsFailedActionAndHostSteps(t *testing.T) {
	app, prepared := stepRecipe(t, `import q from 'quack';q.recipe({id:'entry',run(){
  try{q.runAction('missing')}catch{}
  try{q.host.exec('exit 3')}catch{}
 }})`, nil)
	var events []domain.Event

	outcome, err := app.Run(context.Background(), prepared, recordEvents(&events))

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	require.Len(t, events, 4)
	assert.Equal(t, domain.StepStarted{Step: 1, Kind: domain.StepAction, Label: "missing"}, events[0])
	failed := events[1].(domain.StepFinished)
	assert.Equal(t, domain.StepFailed, failed.Status)
	assert.Equal(t, "preparation_failed", failed.Code)
	assert.Equal(t, domain.StepStarted{Step: 2, Kind: domain.StepHost, Label: "exit 3"}, events[2])
	assert.Equal(t, domain.StepFinished{
		Step:    2,
		Status:  domain.StepFailed,
		Code:    "command_failed",
		Message: "command exited with status 3",
		Command: &domain.CommandResult{ExitCode: 3},
	}, events[3])
}

func TestEscapedStepFailureNamesTheStep(t *testing.T) {
	for name, body := range map[string]string{
		"uncaught": `q.wait(0);q.device.shell('cat missing')`,
		"rethrown": `q.wait(0);try{q.device.shell('cat missing')}catch(e){q.log('cleanup');throw e}`,
	} {
		t.Run(name, func(t *testing.T) {
			app, prepared := stepRecipe(t, "import q from 'quack';q.recipe({id:'entry',run(){"+body+"}})", nil)

			outcome, err := app.Run(context.Background(), prepared, nil)

			require.NoError(t, err)
			assert.Equal(t, domain.RunError, outcome.Status)
			assert.Equal(t, "command_failed", outcome.Code)
			assert.Equal(t, domain.StepID(2), outcome.Step)
		})
	}
}

func TestEscapedTransportFailureNamesTheStep(t *testing.T) {
	app, prepared := stepRecipe(t, `import q from 'quack';q.recipe({id:'entry',run(){q.runAction('echo',{title:'Duck',number:1})}})`, nil)
	app.Executor = recipeAction(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		return domain.Outcome{}, &runner.ExecutionFailure{Cause: errors.New("broken pipe"), Request: domain.RequestUnanswered}
	})
	var events []domain.Event

	outcome, err := app.Run(context.Background(), prepared, recordEvents(&events))

	require.NoError(t, err)
	assert.Equal(t, domain.RunError, outcome.Status)
	assert.Equal(t, domain.StepID(1), outcome.Step)
	require.Len(t, events, 2)
	assert.Equal(t, domain.StepFailed, events[1].(domain.StepFinished).Status)
}

func TestActionPreparationFailureBeforeTheCallIsAStep(t *testing.T) {
	for name, call := range map[string]string{
		"invalidID":      `q.runAction('-bad')`,
		"unserializable": `q.runAction('echo',{title:{toJSON(){throw new Error('nope')}}})`,
	} {
		t.Run(name, func(t *testing.T) {
			app, prepared := stepRecipe(t, "import q from 'quack';q.recipe({id:'entry',run(){try{"+call+"}catch(e){q.log('caught '+e.code)}}})", nil)
			var events []domain.Event

			outcome, err := app.Run(context.Background(), prepared, recordEvents(&events))

			require.NoError(t, err)
			require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
			require.Len(t, events, 3)
			assert.Equal(t, domain.StepAction, events[0].(domain.StepStarted).Kind)
			finished := events[1].(domain.StepFinished)
			assert.Equal(t, domain.StepFailed, finished.Status)
			assert.Equal(t, "preparation_failed", finished.Code)
			assert.Equal(t, domain.Log{Message: "caught preparation_failed"}, events[2])
		})
	}
}

func TestNewRecipeErrorDoesNotNameTheCaughtStep(t *testing.T) {
	for name, body := range map[string]string{
		"error":      `try{q.device.shell('cat missing')}catch(e){throw new Error('setup failed: '+e.code)}`,
		"quackError": `try{q.device.shell('cat missing')}catch(e){q.fail('setup failed',{code:e.code})}`,
	} {
		t.Run(name, func(t *testing.T) {
			app, prepared := stepRecipe(t, "import q from 'quack';q.recipe({id:'entry',run(){"+body+"}})", nil)

			outcome, err := app.Run(context.Background(), prepared, nil)

			require.NoError(t, err)
			assert.Equal(t, domain.RunError, outcome.Status)
			assert.Contains(t, outcome.Message, "setup failed")
			assert.Zero(t, outcome.Step)
		})
	}
}

func TestStepLabelsMaskEnvironmentValues(t *testing.T) {
	app, prepared := stepRecipe(t, `import q from 'quack';q.recipe({id:'entry',params:{account:{type:'string',env:'ACCOUNT'}},run(args){
  q.runAction('echo',{number:1,title:q.env.TOKEN})
  try{q.device.shell('login '+args.account+' '+q.env.TOKEN)}catch{}
 }})`, map[string]string{"TOKEN": "secret-value", "ACCOUNT": "duck@example.com"})
	var events []domain.Event

	outcome, err := app.Run(context.Background(), prepared, recordEvents(&events))

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	require.Len(t, events, 5)
	assert.Equal(t, domain.StepStarted{Step: 1, Kind: domain.StepAction, Label: "echo number=1 title=***"}, events[0])
	assert.Equal(t, domain.StepStarted{Step: 2, Kind: domain.StepShell, Label: "login *** ***"}, events[3])
	assert.Equal(t, "out login *** ***", events[4].(domain.StepFinished).Command.Stdout)
}

func TestStepResultsMaskEnvironmentValues(t *testing.T) {
	app, prepared := stepRecipe(t, `import q from 'quack';q.recipe({id:'entry',run(){
  const reply=q.runAction('echo',{number:1,title:q.env.TOKEN})
  q.log(reply.message+' '+reply.data.title)
  try{q.runAction('echo',{number:2,title:q.env.TOKEN})}catch(e){q.log(e.message)}
 }})`, map[string]string{"TOKEN": "secret-value"})
	app.Executor = recipeAction(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		number, _ := invocation.Arguments()["number"].Value.AsLong()
		title, _ := invocation.Arguments()["title"].Value.AsString()
		if number == 2 {
			return domain.Outcome{Status: domain.RunError, Request: domain.RequestAnswered, Code: "denied", Message: "denied " + title}, nil
		}
		return domain.Outcome{
			Status:  domain.RunOK,
			Request: domain.RequestAnswered,
			Message: "Hello, " + title,
			Data:    json.RawMessage(`{"title":"` + title + `","amount":1.50}`),
		}, nil
	})
	var events []domain.Event

	outcome, err := app.Run(context.Background(), prepared, recordEvents(&events))

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assert.Equal(t, []domain.Event{
		domain.StepStarted{Step: 1, Kind: domain.StepAction, Label: "echo number=1 title=***"},
		domain.StepFinished{Step: 1, Status: domain.StepOK, Message: "Hello, ***", Data: json.RawMessage(`{"title":"***","amount":1.50}`)},
		domain.Log{Message: "Hello, secret-value secret-value"},
		domain.StepStarted{Step: 2, Kind: domain.StepAction, Label: "echo number=2 title=***"},
		domain.StepFinished{Step: 2, Status: domain.StepFailed, Code: "denied", Message: "denied ***"},
		domain.Log{Message: "denied secret-value"},
	}, events)
}

func TestEscapedFailureOutcomeMasksEnvironmentValues(t *testing.T) {
	app, prepared := stepRecipe(t, `import q from 'quack';q.recipe({id:'entry',run(){q.runAction('echo',{number:1,title:q.env.TOKEN})}})`,
		map[string]string{"TOKEN": "secret-value"})
	app.Executor = recipeAction(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		title, _ := invocation.Arguments()["title"].Value.AsString()
		return domain.Outcome{
			Status:  domain.RunError,
			Request: domain.RequestAnswered,
			Code:    "denied",
			Message: "denied " + title,
			Data:    json.RawMessage(`{"title":"` + title + `"}`),
		}, nil
	})
	var events []domain.Event

	outcome, err := app.Run(context.Background(), prepared, recordEvents(&events))

	require.NoError(t, err)
	assert.Equal(t, domain.StepID(1), outcome.Step)
	assert.Equal(t, "denied ***", outcome.Message)
	assert.JSONEq(t, `{"title":"***"}`, string(outcome.Data))
	assert.Equal(t, events[1].(domain.StepFinished).Message, outcome.Message)
}

func TestOnlySecretLengthEnvironmentValuesAreMasked(t *testing.T) {
	const text = "status 1 true en abcde abcdef *** 1234"
	for value, shown := range map[string]string{
		"1":      text,
		"true":   text,
		"en":     text,
		"abcde":  text,
		"abcdef": "status 1 true en abcde *** *** 1234",
	} {
		t.Run(value, func(t *testing.T) {
			app, prepared := stepRecipe(t, `import q from 'quack';q.recipe({id:'entry',params:{
  short:{type:'string',env:'SHORT'},
  count:{type:'number',env:'COUNT'},
  pin:{type:'number',env:'PIN'}
 },run(args){
  q.env.SHORT
  q.wait(1)
  q.runAction('echo',{number:1,title:'status 1 true en abcde abcdef '+args.count+' '+args.pin})
 }})`, map[string]string{"SHORT": value, "COUNT": "1234567", "PIN": "1234"})
			app.Executor = recipeAction(func(
				ctx context.Context,
				invocation domain.PreparedInvocation,
				onLog func(log domain.Log) error,
			) (domain.Outcome, *runner.ExecutionFailure) {
				title, _ := invocation.Arguments()["title"].Value.AsString()
				return domain.Outcome{
					Status:  domain.RunError,
					Request: domain.RequestAnswered,
					Code:    "denied",
					Message: "denied " + title,
					Data:    json.RawMessage(`{"title":"` + title + `"}`),
				}, nil
			})
			var events []domain.Event

			outcome, err := app.Run(context.Background(), prepared, recordEvents(&events))

			require.NoError(t, err)
			assert.Equal(t, []domain.Event{
				domain.StepStarted{Step: 1, Kind: domain.StepWait, Label: "1ms"},
				domain.StepFinished{Step: 1, Status: domain.StepOK},
				domain.StepStarted{Step: 2, Kind: domain.StepAction, Label: "echo number=1 title=" + shown},
				domain.StepFinished{Step: 2, Status: domain.StepFailed, Code: "denied", Message: "denied " + shown},
			}, events)
			assert.Equal(t, "denied "+shown, outcome.Message)
			assert.JSONEq(t, `{"title":"`+shown+`"}`, string(outcome.Data))
		})
	}
}

func TestStepResultsMaskActionEnvironmentFallbacks(t *testing.T) {
	app, prepared := stepRecipe(t, `import q from 'quack';q.recipe({id:'entry',run(){q.runAction('login')}})`,
		map[string]string{"APP_TOKEN": "secret-value"})
	app.Executor = recipeAction(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		token, _ := invocation.Arguments()["token"].Value.AsString()
		return domain.Outcome{
			Status:  domain.RunOK,
			Request: domain.RequestAnswered,
			Message: "signed in with " + token,
			Data:    json.RawMessage(`{"token":"` + token + `"}`),
		}, nil
	})
	var events []domain.Event

	outcome, err := app.Run(context.Background(), prepared, recordEvents(&events))

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assert.Equal(t, []domain.Event{
		domain.StepStarted{Step: 1, Kind: domain.StepAction, Label: "login"},
		domain.StepFinished{Step: 1, Status: domain.StepOK, Message: "signed in with ***", Data: json.RawMessage(`{"token":"***"}`)},
	}, events)
}

func TestStepLabelsMaskEscapedEnvironmentValues(t *testing.T) {
	app, prepared := stepRecipe(t, `import q from 'quack';q.recipe({id:'entry',run(){
  q.runAction('echo',{number:1,tags:[q.env.TOKEN]})
 }})`, map[string]string{"TOKEN": `pa"ss\word`})
	var events []domain.Event

	outcome, err := app.Run(context.Background(), prepared, recordEvents(&events))

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assert.Equal(t, domain.StepStarted{Step: 1, Kind: domain.StepAction, Label: `echo number=1 tags=["***"]`}, events[0])
}

func TestWaitCancellationFinishesTheStepCanceled(t *testing.T) {
	app, prepared := stepRecipe(t, `import q from 'quack';q.recipe({id:'entry',run(){try{q.wait('1h')}catch{}q.wait(0)}})`, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var events []domain.Event
	record := recordEvents(&events)

	outcome, err := app.Run(ctx, prepared, func(event domain.Event) error {
		if _, ok := event.(domain.StepStarted); ok {
			cancel()
		}
		return record(event)
	})

	require.NoError(t, err)
	assert.Equal(t, domain.RunCanceled, outcome.Status)
	assert.True(t, errors.Is(outcome.Cause, context.Canceled))
	assert.Zero(t, outcome.Step)
	assert.Equal(t, []domain.Event{
		domain.StepStarted{Step: 1, Kind: domain.StepWait, Label: "60m00s"},
		domain.StepFinished{Step: 1, Status: domain.StepCanceled},
	}, events)
}

func TestCancellationAfterActionReplyStaysCanceled(t *testing.T) {
	app, prepared := stepRecipe(t, `import q from 'quack';q.recipe({id:'entry',run(){try{q.runAction('reject')}catch{}q.wait(0)}})`, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.Executor = recipeAction(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		cancel()
		return domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered, Message: "accepted"}, nil
	})
	var events []domain.Event

	outcome, err := app.Run(ctx, prepared, recordEvents(&events))

	require.NoError(t, err)
	assert.Equal(t, domain.RunCanceled, outcome.Status)
	assert.Equal(t, domain.RequestAnswered, outcome.Request)
	assert.Equal(t, []domain.Event{
		domain.StepStarted{Step: 1, Kind: domain.StepAction, Label: "reject"},
		domain.StepFinished{Step: 1, Status: domain.StepOK, Message: "accepted"},
	}, events)
}

func TestStepFinishDeliveryFailureStopsTheRecipe(t *testing.T) {
	app, prepared := stepRecipe(t, `import q from 'quack';q.recipe({id:'entry',run(){try{q.wait(0)}catch{}q.wait(0)}})`, nil)
	sink := errors.New("output closed")
	var events []domain.Event

	outcome, err := app.Run(context.Background(), prepared, func(event domain.Event) error {
		events = append(events, event)
		if _, ok := event.(domain.StepFinished); ok {
			return sink
		}
		return nil
	})

	require.NoError(t, err)
	assert.Equal(t, domain.RunDeliveryFailed, outcome.Status)
	assert.ErrorIs(t, outcome.Cause, sink)
	assert.Len(t, events, 2)
}
