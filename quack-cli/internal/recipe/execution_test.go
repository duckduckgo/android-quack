package recipe_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/recipe"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRecipeReceivesNativeNumericDefaultsAndRegistrationReturnsVoid(t *testing.T) {
	app, prepared := preparedRecipe(t, `import q from 'quack'
 const handle=q.recipe({id:'entry',params:{
  id:{type:'bigint',default:123456789012345678901234567890n},
  count:{type:'number',default:1.5},
  title:{type:'string',default:''},tags:{type:'string_list',default:[]},
  optional:{type:'string'}
 },run(args){return {...args,id:args.id+1n,types:[typeof args.id,typeof args.count],registration:typeof handle,missing:args.optional===undefined,nested:typeof q.runRecipe}}})`, nil)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assertRecipeData(
		t,
		`{"id":123456789012345678901234567891,"count":1.5,"title":"","tags":[],"types":["bigint","number"],"registration":"undefined","missing":true,"nested":"undefined"}`,
		outcome.Data,
	)
}

func TestRecipeAbsentArgumentsHaveNoInheritedValues(t *testing.T) {
	app, prepared := preparedRecipe(t, `
import quack from 'quack'

quack.recipe({
  id: 'entry',
  params: {
    constructor: { type: 'string' },
    toString: { type: 'string' },
    hasOwnProperty: { type: 'string' },
    ['__proto__']: { type: 'string' },
  },
  run(args) {
    return {
      constructorIsUndefined: args.constructor === undefined,
      toStringIsUndefined: args.toString === undefined,
      hasOwnPropertyIsUndefined: args.hasOwnProperty === undefined,
      protoIsUndefined: args.__proto__ === undefined,
      constructorIsPresent: 'constructor' in args,
      keys: Object.keys(args),
    }
  },
})
`, nil)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assertRecipeData(t, `{
  "constructorIsUndefined": true,
  "toStringIsUndefined": true,
  "hasOwnPropertyIsUndefined": true,
  "protoIsUndefined": true,
  "constructorIsPresent": false,
  "keys": []
}`, outcome.Data)
}

func TestRecipeSpecialArgumentDefaultsSerializeAsData(t *testing.T) {
	app, prepared := preparedRecipe(t, `
import quack from 'quack'

quack.recipe({
  id: 'entry',
  params: {
    ['__proto__']: { type: 'string', default: 'Duck' },
    constructor: { type: 'bigint', default: 9007199254740993n },
    toString: { type: 'string_list', default: ['default'] },
    hasOwnProperty: { type: 'boolean', default: true },
  },
  run(args) {
    return args
  },
})
`, nil)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assertRecipeData(t, `{
  "__proto__": "Duck",
  "constructor": 9007199254740993,
  "toString": ["default"],
  "hasOwnProperty": true
}`, outcome.Data)
}

func TestRecipeSuppliedSpecialArgumentsAreOwnEnumerableData(t *testing.T) {
	app, _ := preparedRecipe(t, `
import quack from 'quack'

quack.recipe({
  id: 'entry',
  params: {
    ['__proto__']: { type: 'string_list', default: ['default'] },
    constructor: { type: 'string', default: 'default' },
    toString: { type: 'string_list', default: ['default'] },
    hasOwnProperty: { type: 'boolean', default: true },
  },
  run(args) {
    return {
      values: { ...args },
      prototypeIsNull: Object.getPrototypeOf(args) === null,
    }
  },
})
`, nil)
	prepared, err := app.Prepare(context.Background(), domain.Invocation{
		Name: "entry",
		Kind: domain.RecipeKind,
		Inputs: map[string]domain.Input{
			"__proto__":      domain.LiteralInput([]string{"Duck"}),
			"constructor":    domain.LiteralInput(""),
			"toString":       domain.LiteralInput([]string{}),
			"hasOwnProperty": domain.LiteralInput(false),
		},
	}, nil)
	require.NoError(t, err)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assertRecipeData(t, `{
  "values": {
    "__proto__": ["Duck"],
    "constructor": "",
    "toString": [],
    "hasOwnProperty": false
  },
  "prototypeIsNull": true
}`, outcome.Data)
}

func TestRecipeActionValuesAndLogsPreserveExactIntegers(t *testing.T) {
	app, prepared := preparedRecipe(t, `import q from 'quack'
 q.recipe({id:'entry',run(){
  const values=[]
  for(const number of [9007199254740993n,9223372036854775807n,-9223372036854775808n]){
   const response=q.runAction<{integer:bigint}>('echo',{number,title:'${LITERAL}',tags:[]})
   values.push({value:response.data.integer+1n,kind:typeof response.data.integer,message:response.message,logs:response.logs})
  }
  return values
 }})`, nil)
	var calls []int64
	app.Executor = recipeAction(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		value, ok := invocation.Arguments()["number"].Value.AsLong()
		require.True(t, ok)
		title, ok := invocation.Arguments()["title"].Value.AsString()
		require.True(t, ok)
		assert.Equal(t, "${LITERAL}", title)
		calls = append(calls, value)
		if err := onLog(domain.Log{Message: "progress", Data: json.RawMessage(`{"id":9007199254740993}`)}); err != nil {
			return domain.Outcome{}, &runner.ExecutionFailure{Cause: err}
		}
		return domain.Outcome{
			Status:  domain.RunOK,
			Request: domain.RequestAnswered,
			Message: "done",
			Data:    json.RawMessage(`{"integer":9007199254740993}`),
		}, nil
	})
	var logs []domain.Log

	outcome, err := app.Run(context.Background(), prepared, func(event domain.Event) error {
		if log, ok := event.(domain.Log); ok {
			logs = append(logs, log)
		}
		return nil
	})

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assert.Equal(t, []int64{9007199254740993, 9223372036854775807, -9223372036854775808}, calls)
	assert.Len(t, logs, 3)
	expected := `[{"value":9007199254740994,"kind":"bigint","message":"done","logs":[{"message":"progress","data":{"id":9007199254740993}}]},{"value":9007199254740994,"kind":"bigint","message":"done","logs":[{"message":"progress","data":{"id":9007199254740993}}]},{"value":9007199254740994,"kind":"bigint","message":"done","logs":[{"message":"progress","data":{"id":9007199254740993}}]}]`
	assertRecipeData(t, expected, outcome.Data)
}

func TestRecipeUsesLosslessGlobalJSON(t *testing.T) {
	app, prepared := preparedRecipe(t, `import q from 'quack'
 q.recipe({id:'entry',run(){
  const data=JSON.parse('{"id":9223372036854775807,"count":1,"text":"123n","ratio":1.5}')
  return {text:JSON.stringify(data),types:[typeof data.id,typeof data.count,typeof data.text],next:data.id+1n}
 }})`, nil)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assertRecipeData(
		t,
		`{"text":"{\"id\":9223372036854775807,\"count\":1,\"text\":\"123n\",\"ratio\":1.5}","types":["bigint","number","string"],"next":9223372036854775808}`,
		outcome.Data,
	)
}

func TestActionFailureAndPreparationFailureAreRecoverable(t *testing.T) {
	app, prepared := preparedRecipe(t, `import q from 'quack'
 q.recipe({id:'entry',run(){const errors=[];
  try{q.runAction('echo',{number:9223372036854775808n})}catch(e){errors.push(e.code)}
  try{q.runAction('reject')}catch(e){errors.push(e.code);errors.push(e.data.id)}
  return errors
 }})`, nil)
	calls := 0
	app.Executor = recipeAction(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		calls++
		assert.Equal(t, "reject", invocation.Capability().ID().Name())
		return domain.Outcome{
			Status:  domain.RunError,
			Request: domain.RequestAnswered,
			Code:    "rejected",
			Message: "No",
			Data:    json.RawMessage(`{"id":9223372036854775807}`),
		}, nil
	})

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assert.Equal(t, 1, calls)
	assertRecipeData(t, `["preparation_failed","rejected",9223372036854775807]`, outcome.Data)
}

func TestRecipeReturnConversion(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		expected string
		status   domain.RunStatus
	}{
		{"undefined", "return", "", domain.RunOK},
		{"null", "return null", "null", domain.RunOK},
		{"bigint", "return 123456789012345678901234567890n", "123456789012345678901234567890", domain.RunOK},
		{"object undefined", "return {omit:undefined,items:[undefined]}", `{"items":[null]}`, domain.RunOK},
		{"date", "return new Date()", "", domain.RunError},
		{"map", "return new Map()", "", domain.RunError},
		{"function", "return {bad:()=>1}", "", domain.RunError},
		{"symbol", "return Symbol('bad')", "", domain.RunError},
		{"nan", "return NaN", "", domain.RunError},
		{"infinity", "return {bad:Infinity}", "", domain.RunError},
		{"cycle", "const value={};value.self=value;return value", "", domain.RunError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, prepared := preparedRecipe(t, "import q from 'quack';q.recipe({id:'entry',run(){"+tc.body+"}})", nil)

			outcome, err := app.Run(context.Background(), prepared, nil)

			require.NoError(t, err)
			require.Equal(t, tc.status, outcome.Status, outcome.Message)
			assertRecipeData(t, tc.expected, outcome.Data)
		})
	}
}

func TestProgramRetainsCompiledSourceSnapshotAndFreshRunState(t *testing.T) {
	dir := t.TempDir()
	path := sourceFile(t, dir, "recipes.ts", `import q from 'quack';let count=0;q.recipe({id:'entry',run(){return ++count}})`)
	app, prepared := preparedRecipeFile(t, path, nil)
	require.NoError(t, os.WriteFile(path, []byte(`throw new Error('edited after preparation')`), 0600))

	first, err := app.Run(context.Background(), prepared, nil)
	require.NoError(t, err)
	second, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, first.Status, first.Message)
	require.Equal(t, domain.RunOK, second.Status, second.Message)
	assertRecipeData(t, "1", first.Data)
	assertRecipeData(t, "1", second.Data)
}

func TestImportedOrdinaryFunctionsReplaceNestedRecipes(t *testing.T) {
	dir := t.TempDir()
	sourceFile(t, dir, "helpers.ts", `export function next(value:bigint){return value+1n}`)
	path := sourceFile(
		t,
		dir,
		"recipes.ts",
		`import q from 'quack';import {next} from './helpers';q.recipe({id:'entry',run(){return {id:next(1n)}}})`,
	)
	app, prepared := preparedRecipeFile(t, path, nil)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assertRecipeData(t, `{"id":2}`, outcome.Data)
}

func TestCancellationInterruptsInfiniteJavaScript(t *testing.T) {
	app, prepared := preparedRecipe(t, `import q from 'quack';q.recipe({id:'entry',run(){q.log('started');while(true){}}})`, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan domain.Outcome, 1)
	go func() {
		outcome, _ := app.Run(ctx, prepared, func(domain.Event) error { cancel(); return nil })
		done <- outcome
	}()

	select {
	case outcome := <-done:
		assert.Equal(t, domain.RunCanceled, outcome.Status)
	case <-time.After(5 * time.Second):
		t.Fatal("cancellation did not interrupt JavaScript")
	}
}

func TestCancellationJoinsActiveActionAndPreventsRecovery(t *testing.T) {
	app, prepared := preparedRecipe(
		t,
		`import q from 'quack';q.recipe({id:'entry',run(){try{q.runAction('reject')}catch{}q.host.exec('touch forbidden')}})`,
		nil,
	)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	joined := false
	app.Executor = recipeAction(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		cancel()
		<-ctx.Done()
		joined = true
		return domain.Outcome{}, &runner.ExecutionFailure{Cause: ctx.Err(), Request: domain.RequestUnanswered}
	})

	outcome, err := app.Run(ctx, prepared, nil)

	require.NoError(t, err)
	assert.True(t, joined)
	assert.Equal(t, domain.RunCanceled, outcome.Status)
	assert.Equal(t, domain.RequestUnanswered, outcome.Request)
	_, err = os.Stat(filepath.Join(filepath.Dir(prepared.Invocation().Capability().Source()), "forbidden"))
	assert.True(t, os.IsNotExist(err))
}

func TestLogDeliveryFailureCannotBeCaughtToContinue(t *testing.T) {
	app, prepared := preparedRecipe(
		t,
		`import q from 'quack';q.recipe({id:'entry',run(){try{q.log('started')}catch{}q.runAction('reject')}})`,
		nil,
	)
	sink := errors.New("output closed")
	app.Executor = recipeAction(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		t.Fatal("action started after failed delivery")
		return domain.Outcome{}, nil
	})

	outcome, err := app.Run(context.Background(), prepared, func(domain.Event) error { return sink })

	require.NoError(t, err)
	assert.Equal(t, domain.RunDeliveryFailed, outcome.Status)
	assert.ErrorIs(t, outcome.Cause, sink)
}

func TestCaughtUncertainActionFailureRetainsRequestState(t *testing.T) {
	app, prepared := preparedRecipe(
		t,
		`import q from 'quack';q.recipe({id:'entry',run(){try{q.runAction('reject')}catch{}return 'recovered'}})`,
		nil,
	)
	app.Executor = recipeAction(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		return domain.Outcome{}, &runner.ExecutionFailure{Cause: errors.New("connection lost"), Request: domain.RequestUnanswered}
	})

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assert.Equal(t, domain.RequestUnanswered, outcome.Request)
	assertRecipeData(t, `"recovered"`, outcome.Data)
}

func TestRecipeProgramZeroValueCannotStart(t *testing.T) {
	var program recipe.Program

	_, err := program.Start(context.Background(), runner.RecipeEnvironment{})

	require.Error(t, err)
}

func TestThrownPrimitiveAndThrowingErrorPropertiesBecomeRecipeFailures(t *testing.T) {
	for _, expression := range []string{"null", "undefined", "'message'", "{get name(){throw new Error('getter')}}"} {
		t.Run(expression, func(t *testing.T) {
			app, prepared := preparedRecipe(t, "import q from 'quack';q.recipe({id:'entry',run(){throw "+expression+"}})", nil)

			outcome, err := app.Run(context.Background(), prepared, nil)

			require.NoError(t, err)
			assert.Equal(t, domain.RunError, outcome.Status)
			assert.Equal(t, "recipe_failed", outcome.Code)
			assert.NotEmpty(t, outcome.Message)
		})
	}
}

func TestRecipeRejectsInvalidUnicodeAtDataAndArgumentBoundaries(t *testing.T) {
	cases := []string{`return '\ud800'`, `q.runAction('echo',{number:1,title:'\ud800'})`, `q.log('data',{bad:'\ud800'})`}
	for _, body := range cases {
		t.Run(body, func(t *testing.T) {
			app, prepared := preparedRecipe(t, "import q from 'quack';q.recipe({id:'entry',run(){"+body+"}})", nil)
			app.Executor = recipeAction(func(
				ctx context.Context,
				invocation domain.PreparedInvocation,
				onLog func(log domain.Log) error,
			) (domain.Outcome, *runner.ExecutionFailure) {
				t.Fatal("invalid Unicode started action")
				return domain.Outcome{}, nil
			})

			outcome, err := app.Run(context.Background(), prepared, nil)

			require.NoError(t, err)
			assert.Equal(t, domain.RunError, outcome.Status)
		})
	}
}

func TestActionDataRejectsFloatingPointOverflowBeforeConsumption(t *testing.T) {
	app, prepared := preparedRecipe(
		t,
		`import q from 'quack';q.recipe({id:'entry',run(){q.runAction('reject');return 'must not reach'}})`,
		nil,
	)
	app.Executor = recipeAction(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		return domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered, Data: json.RawMessage(`{"value":1e400}`)}, nil
	})

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.RunError, outcome.Status)
	assert.Equal(t, domain.RequestAnswered, outcome.Request)
	assert.Contains(t, outcome.Message, "finite")
}

func TestCancellationInterruptsResultGetterDuringSerialization(t *testing.T) {
	app, prepared := preparedRecipe(
		t,
		`import q from 'quack';q.recipe({id:'entry',run(){return {get value(){q.log('serializing');while(true){}}}}})`,
		nil,
	)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	outcome, err := app.Run(ctx, prepared, func(domain.Event) error { cancel(); return nil })

	require.NoError(t, err)
	assert.Equal(t, domain.RunCanceled, outcome.Status)
}
