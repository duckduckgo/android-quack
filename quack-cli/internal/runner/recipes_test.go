package runner_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNestedCallsUsePreparedCatalogEnvironmentAndTarget(t *testing.T) {
	client := actionClient(t, "inspect", domain.ParameterSpec{
		Name:        "title",
		Kind:        domain.StringKind,
		Environment: "TITLE",
	})
	action := client.catalog.All()[0]
	recipe := capabilityDefinition(t, domain.RecipeKind, "setup")
	local := capabilityCatalog(t, recipe)
	env := map[string]string{
		"TITLE": "original",
	}
	program := &recipeProgram{}
	program.execute = func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		call runner.ActionCall,
		onEvent func(event domain.Event) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		result, err := call(ctx, action.ID(), nil)
		require.NoError(t, err)
		return result.Outcome, nil
	}
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{
				Catalog: local,
				Recipes: program,
			}, nil
		},
		Executor: executorFunc(func(
			ctx context.Context,
			invocation domain.PreparedInvocation,
			onLog func(log domain.Log) error,
		) (domain.Outcome, *runner.ExecutionFailure) {
			assert.Equal(t, domain.Target{
				Serial:  "phone",
				Package: "com.example.app",
			}, invocation.Target())
			value, ok := invocation.Arguments()["title"].Value.AsString()
			assert.True(t, ok)
			assert.Equal(t, "original", value)
			return domain.Outcome{
				Status:  domain.RunOK,
				Request: domain.RequestAnswered,
				Message: "child completed",
			}, nil
		}),
	}
	prepared, err := app.Prepare(context.Background(), domain.Invocation{
		Name: "setup",
	}, env)
	require.NoError(t, err)
	env["TITLE"] = "changed"
	app.Catalog = catalogClient{
		forbidDiscovery: true,
		forbidDescribe:  true,
	}
	app.LocalCatalog = func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
		t.Fatal("run rediscovered recipes")
		return runner.LocalCapabilities{}, nil
	}
	assert.Zero(t, program.starts)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunOK,
		Request: domain.RequestAnswered,
		Message: "child completed",
	}, outcome)
	assert.Equal(t, 1, program.starts)
	assert.True(t, program.closed)
}

func TestRecipeCallRejectsAnotherRecipe(t *testing.T) {
	client := actionClient(t, "inspect")
	recipe := capabilityDefinition(t, domain.RecipeKind, "again")
	local := capabilityCatalog(t, recipe)
	program := &recipeProgram{}
	calls := 0
	program.execute = func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		call runner.ActionCall,
		onEvent func(event domain.Event) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		calls++
		result, err := call(ctx, recipe.ID(), nil)
		if err != nil {
			return domain.Outcome{
				Status:  domain.RunError,
				Request: domain.RequestNotSent,
				Message: err.Error(),
			}, nil
		}
		return result.Outcome, nil
	}
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{
				Catalog: local,
				Recipes: program,
			}, nil
		},
	}
	prepared, err := app.Prepare(context.Background(), domain.Invocation{
		Name: "again",
	}, nil)
	require.NoError(t, err)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, 1, calls)
	assert.Equal(t, domain.RunError, outcome.Status)
	assert.Equal(t, "recipes can invoke only actions", outcome.Message)
	assert.Equal(t, 1, program.starts)
	assert.True(t, program.closed)
}

func TestRecipeCannotCatchDeliveryFailureAndRunAnotherChild(t *testing.T) {
	client := actionClient(t, "inspect")
	action := client.catalog.All()[0]
	recipe := capabilityDefinition(t, domain.RecipeKind, "setup")
	local := capabilityCatalog(t, recipe)
	sinkError := errors.New("output closed")
	executions := 0
	program := &recipeProgram{}
	program.execute = func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		call runner.ActionCall,
		onEvent func(event domain.Event) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		child, err := call(ctx, action.ID(), nil)
		require.NoError(t, err)
		assert.Equal(t, domain.RunDeliveryFailed, child.Outcome.Status)
		_, err = call(ctx, action.ID(), nil)
		require.NoError(t, err)
		return domain.Outcome{
			Status:  domain.RunOK,
			Request: domain.RequestUnanswered,
		}, nil
	}
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{
				Catalog: local,
				Recipes: program,
			}, nil
		},
		Executor: executorFunc(func(
			ctx context.Context,
			invocation domain.PreparedInvocation,
			onLog func(log domain.Log) error,
		) (domain.Outcome, *runner.ExecutionFailure) {
			executions++
			err := onLog(domain.Log{
				Message: "started",
			})
			return domain.Outcome{}, &runner.ExecutionFailure{
				Cause:   err,
				Request: domain.RequestUnanswered,
			}
		}),
	}
	prepared, err := app.Prepare(context.Background(), domain.Invocation{
		Name: "setup",
	}, nil)
	require.NoError(t, err)

	outcome, err := app.Run(context.Background(), prepared, func(domain.Event) error {
		return sinkError
	})

	require.NoError(t, err)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunDeliveryFailed,
		Request: domain.RequestUnanswered,
		Message: "output closed",
		Cause:   sinkError,
	}, outcome)
	assert.Equal(t, 1, executions)
	assert.True(t, program.closed)
}

func TestRecipeLogDeliveryFailureRetainsCauseAndBlocksChildren(t *testing.T) {
	client := actionClient(t, "inspect")
	action := client.catalog.All()[0]
	recipe := capabilityDefinition(t, domain.RecipeKind, "setup")
	local := capabilityCatalog(t, recipe)
	sinkError := errors.New("output closed")
	program := &recipeProgram{}
	program.execute = func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		call runner.ActionCall,
		onEvent func(event domain.Event) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		require.ErrorIs(t, onEvent(domain.Log{
			Message: "starting",
		}), sinkError)
		child, err := call(ctx, action.ID(), nil)
		require.NoError(t, err)
		assert.Equal(t, domain.RunDeliveryFailed, child.Outcome.Status)
		return domain.Outcome{
			Status:  domain.RunDeliveryFailed,
			Request: domain.RequestNotSent,
			Message: "serialized failure",
		}, nil
	}
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{
				Catalog: local,
				Recipes: program,
			}, nil
		},
		Executor: executorFunc(func(
			ctx context.Context,
			invocation domain.PreparedInvocation,
			onLog func(log domain.Log) error,
		) (domain.Outcome, *runner.ExecutionFailure) {
			t.Fatal("failed output started child action")
			return domain.Outcome{}, nil
		}),
	}
	prepared, err := app.Prepare(context.Background(), domain.Invocation{
		Name: "setup",
	}, nil)
	require.NoError(t, err)

	outcome, err := app.Run(context.Background(), prepared, func(domain.Event) error {
		return sinkError
	})

	require.NoError(t, err)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunDeliveryFailed,
		Request: domain.RequestNotSent,
		Message: "output closed",
		Cause:   sinkError,
	}, outcome)
	assert.True(t, program.closed)
}

func TestMissingRecipeProgramReturnsTerminalOutcome(t *testing.T) {
	client := actionClient(t, "inspect")
	definition := capabilityDefinition(t, domain.RecipeKind, "setup")
	local := capabilityCatalog(t, definition)
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{
				Catalog: local,
			}, nil
		},
	}
	prepared, err := app.Prepare(context.Background(), domain.Invocation{
		Name: "setup",
	}, nil)
	require.NoError(t, err)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunError,
		Request: domain.RequestNotSent,
		Code:    "recipe_failed",
		Message: "recipe program is unavailable",
	}, outcome)
}

func TestRecipeCannotCatchCanceledActionAndRunAnother(t *testing.T) {
	client := actionClient(t, "inspect")
	action := client.catalog.All()[0]
	recipe := capabilityDefinition(t, domain.RecipeKind, "setup")
	local := capabilityCatalog(t, recipe)
	program := &recipeProgram{}
	program.execute = func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		call runner.ActionCall,
		onEvent func(event domain.Event) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		childContext, cancel := context.WithCancel(ctx)
		cancel()
		child, err := call(childContext, action.ID(), nil)
		require.NoError(t, err)
		assert.Equal(t, domain.RunCanceled, child.Outcome.Status)
		child, err = call(ctx, action.ID(), nil)
		require.NoError(t, err)
		assert.Equal(t, domain.RunCanceled, child.Outcome.Status)
		return domain.Outcome{Status: domain.RunOK, Request: domain.RequestNotSent}, nil
	}
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{Catalog: local, Recipes: program}, nil
		},
		Executor: executorFunc(func(
			ctx context.Context,
			invocation domain.PreparedInvocation,
			onLog func(log domain.Log) error,
		) (domain.Outcome, *runner.ExecutionFailure) {
			t.Fatal("canceled recipe started an action")
			return domain.Outcome{}, nil
		}),
	}
	prepared, err := app.Prepare(context.Background(), domain.Invocation{Name: "setup"}, nil)
	require.NoError(t, err)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.RunCanceled, outcome.Status)
	assert.ErrorIs(t, outcome.Cause, context.Canceled)
	assert.Equal(t, domain.RequestNotSent, outcome.Request)
	assert.Equal(t, 1, program.starts)
	assert.True(t, program.closed)
}

func TestActionCallReturnsOrderedLogsWithIndependentExactData(t *testing.T) {
	client := actionClient(t, "inspect")
	action := client.catalog.All()[0]
	recipe := capabilityDefinition(t, domain.RecipeKind, "setup")
	source := json.RawMessage(`9223372036854775807`)
	expected := []domain.Log{
		{Message: "number", Data: json.RawMessage(`9223372036854775807`)},
		{Message: "null", Data: json.RawMessage(`null`)},
		{Message: "absent"},
	}
	terminal := domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered, Message: "done"}
	var result runner.ActionResult
	var delivered []domain.Log
	program := &recipeProgram{}
	program.execute = func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		call runner.ActionCall,
		onEvent func(event domain.Event) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		var err error
		result, err = call(ctx, action.ID(), nil)

		require.NoError(t, err)
		assert.Equal(t, terminal, result.Outcome)
		assert.Equal(t, expected, result.Logs)
		assert.Len(t, delivered, 3)
		result.Logs[1].Data[0] = 'N'
		assert.Equal(t, json.RawMessage(`null`), delivered[1].Data)
		return result.Outcome, nil
	}
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{Catalog: capabilityCatalog(t, recipe), Recipes: program}, nil
		},
		Executor: executorFunc(func(
			ctx context.Context,
			invocation domain.PreparedInvocation,
			onLog func(log domain.Log) error,
		) (domain.Outcome, *runner.ExecutionFailure) {
			require.NoError(t, onLog(domain.Log{Message: "number", Data: source}))
			require.NoError(t, onLog(domain.Log{Message: "null", Data: json.RawMessage(`null`)}))
			require.NoError(t, onLog(domain.Log{Message: "absent"}))
			source[1] = '0'
			return terminal, nil
		}),
	}
	prepared, err := app.Prepare(context.Background(), domain.Invocation{Name: "setup"}, nil)
	require.NoError(t, err)

	outcome, err := app.Run(context.Background(), prepared, func(event domain.Event) error {
		entry := event.(domain.Log)
		delivered = append(delivered, entry)
		if entry.Message == "number" {
			entry.Data[0] = '8'
		}
		return nil
	})

	require.NoError(t, err)
	assert.Equal(t, terminal, outcome)
	assert.Equal(t, json.RawMessage(`9223372036854775807`), result.Logs[0].Data)
	assert.Equal(t, []domain.Log{
		{Message: "number", Data: json.RawMessage(`8023372036854775807`)},
		{Message: "null", Data: json.RawMessage(`null`)},
		{Message: "absent"},
	}, delivered)
}
