package runner_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPreparationSucceedsWithoutExecutor(t *testing.T) {
	client := actionClient(t, "inspect", domain.ParameterSpec{
		Name: "message",
		Kind: domain.StringKind,
	})
	app := runner.Runner{
		Catalog: client,
		TargetVariables: func(target domain.Target) map[string]string {
			return map[string]string{
				"DEVICE_SERIAL": target.Serial,
			}
		},
	}
	request := domain.Invocation{
		Name: "inspect",
		Inputs: map[string]domain.Input{
			"message": domain.TextInput("${GREETING}-${DEVICE_SERIAL}"),
		},
	}
	environment := map[string]string{
		"GREETING": "hello",
	}

	prepared, err := app.Prepare(context.Background(), request, environment)

	require.NoError(t, err)
	assert.True(t, prepared.Valid())
	assert.Equal(t, domain.Target{
		Serial:  "phone",
		Package: "com.example.app",
	}, prepared.Invocation().Target())
	assert.Equal(t, "inspect", prepared.Invocation().Capability().ID().Name())
	argument := prepared.Invocation().Arguments()["message"]
	text, ok := argument.Value.AsString()
	require.True(t, ok)
	assert.Equal(t, "hello-phone", text)
	assert.Equal(t, domain.ExplicitSource, argument.Source)
}

func TestPreparationReportsEquivalentTextAndLiteralArgumentProblems(t *testing.T) {
	client := actionClient(t, "inspect", domain.ParameterSpec{
		Name: "enabled",
		Kind: domain.BoolKind,
	})
	cases := []struct {
		name  string
		input domain.Input
	}{
		{
			"text",
			domain.TextInput("yes"),
		},
		{
			"literal",
			domain.LiteralInput("yes"),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := domain.Invocation{
				Name: "inspect",
				Inputs: map[string]domain.Input{
					"enabled": tc.input,
				},
			}
			app := runner.Runner{
				Catalog: client,
			}

			prepared, err := app.Prepare(context.Background(), request, nil)

			var problem *domain.ArgumentError
			require.ErrorAs(t, err, &problem)
			assert.Equal(t, domain.Target{
				Serial:  "phone",
				Package: "com.example.app",
			}, problem.Target)
			assert.Equal(t, "inspect", problem.Capability.Name())
			assert.Equal(t, []domain.ArgumentProblem{
				{
					Category:  domain.InvalidValueCategory,
					Parameter: "enabled",
					Field:     "value",
					Source:    domain.ExplicitSource,
				},
			}, problem.Problems)
			assert.False(t, prepared.Valid())
		})
	}
}

func TestPreparationReportsMissingCatalogAction(t *testing.T) {
	client := actionClient(t, "available")
	request := domain.Invocation{
		Name: "missing",
	}
	app := runner.Runner{
		Catalog: client,
	}

	prepared, err := app.Prepare(context.Background(), request, nil)

	var lookup *runner.LookupError
	require.ErrorAs(t, err, &lookup)
	assert.Equal(t, domain.Target{
		Serial:  "phone",
		Package: "com.example.app",
	}, lookup.Target)
	var problem *domain.CatalogError
	require.ErrorAs(t, err, &problem)
	assert.Same(t, problem, lookup.Cause)
	assert.Equal(t, domain.MissingCatalogCapability, problem.Code)
	assert.Equal(t, "missing", problem.Name)
	assert.False(t, prepared.Valid())
}

func TestPreparationRejectsInvalidUnqualifiedNameBeforeDiscovery(t *testing.T) {
	client := actionClient(t, "available")
	client.forbidDiscovery = true
	request := domain.Invocation{
		Name: "bad name",
	}
	app := runner.Runner{
		Catalog: client,
	}

	prepared, err := app.Prepare(context.Background(), request, nil)

	var problem *domain.CapabilityError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, domain.InvalidCapabilityID, problem.Code)
	assert.Equal(t, "name", problem.Field)
	assert.Equal(t, "bad name", problem.Name)
	assert.Equal(t, runner.PreparedInvocation{}, prepared)
}

func TestPreparationRejectsInvalidActionNameBeforeDiscovery(t *testing.T) {
	client := actionClient(t, "available")
	client.forbidDiscovery = true
	app := runner.Runner{Catalog: client}
	names := []string{"action:refresh", "odśwież"}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			request := domain.Invocation{Name: name, Kind: domain.ActionKind}

			prepared, err := app.Prepare(context.Background(), request, nil)

			var problem *domain.CapabilityError
			require.ErrorAs(t, err, &problem)
			assert.Equal(t, domain.InvalidCapabilityID, problem.Code)
			assert.Equal(t, "name", problem.Field)
			assert.Equal(t, name, problem.Name)
			assert.Equal(t, domain.ActionKind, problem.Kind)
			assert.Equal(t, runner.PreparedInvocation{}, prepared)
		})
	}
}

func TestPreparationAcceptsUnqualifiedRecipeLiteralNames(t *testing.T) {
	names := []string{"recipe:setup", "odśwież"}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			client := actionClient(t, "inspect")
			recipe := capabilityDefinition(t, domain.RecipeKind, name)
			local := capabilityCatalog(t, recipe)
			app := runner.Runner{
				Catalog: client,
				LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
					return runner.LocalCapabilities{Catalog: local}, nil
				},
			}

			prepared, err := app.Prepare(context.Background(), domain.Invocation{Name: name}, nil)

			require.NoError(t, err)
			assert.True(t, prepared.Valid())
			assert.Equal(t, recipe.ID(), prepared.Invocation().Capability().ID())
		})
	}
}

func TestPreparationReportsAmbiguousTargets(t *testing.T) {
	client := actionClient(t, "inspect")
	client.devices[0].Packages = append(client.devices[0].Packages, "com.example.second")
	request := domain.Invocation{
		Name: "inspect",
	}
	app := runner.Runner{
		Catalog: client,
	}

	prepared, err := app.Prepare(context.Background(), request, nil)

	var problem *domain.TargetError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, domain.AmbiguousTarget, problem.Code)
	assert.Equal(t, []domain.Target{
		{
			Serial:  "phone",
			Package: "com.example.app",
		},
		{
			Serial:  "phone",
			Package: "com.example.second",
		},
	}, problem.Candidates)
	assert.False(t, prepared.Valid())
}

func TestRunRejectsUnpreparedInvocationBeforeExecution(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	executor := executorFunc(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		t.Fatal("unprepared invocation reached executor")
		return domain.Outcome{}, nil
	})
	app := runner.Runner{
		Executor: executor,
	}

	outcome, err := app.Run(ctx, runner.PreparedInvocation{}, nil)

	assert.ErrorIs(t, err, runner.ErrUnprepared)
	assert.Equal(t, domain.Outcome{}, outcome)
}

func TestRunCanceledBeforeExecutionDoesNotDispatch(t *testing.T) {
	prepared := preparedInvocation(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	executor := executorFunc(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		t.Fatal("canceled invocation reached executor")
		return domain.Outcome{}, nil
	})
	app := runner.Runner{
		Executor: executor,
	}

	outcome, err := app.Run(ctx, prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunCanceled,
		Request: domain.RequestNotSent,
		Message: "context canceled",
		Cause:   context.Canceled,
	}, outcome)
}

func TestRunDeliversOrderedLogsBeforeAppReply(t *testing.T) {
	prepared := preparedInvocation(t)
	logs := []domain.Log{
		{
			Message: "first",
		},
		{
			Message: "second",
			Data:    json.RawMessage("null"),
		},
		{
			Message: "exact",
			Data:    json.RawMessage("1.000000000000000001e-20"),
		},
	}
	reply := domain.Outcome{
		Status:  domain.RunOK,
		Request: domain.RequestAnswered,
		Message: "done",
		Data:    json.RawMessage("18446744073709551617"),
	}
	executor := executorFunc(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		assert.Equal(t, prepared.Invocation(), invocation)
		for _, log := range logs {
			require.NoError(t, onLog(log))
		}
		return reply, nil
	})
	var delivered []domain.Log
	app := runner.Runner{
		Executor: executor,
	}

	outcome, err := app.Run(context.Background(), prepared, func(event domain.Event) error {
		log := event.(domain.Log)
		delivered = append(delivered, log)
		return nil
	})

	require.NoError(t, err)
	assert.Equal(t, logs, delivered)
	assert.Equal(t, reply, outcome)
}

func TestRunDiscardsLogsWithoutCallback(t *testing.T) {
	prepared := preparedInvocation(t)
	reply := domain.Outcome{
		Status:  domain.RunError,
		Request: domain.RequestAnswered,
		Code:    "rejected",
		Message: "no",
		Data:    json.RawMessage("null"),
	}
	executor := executorFunc(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		require.NoError(t, onLog(domain.Log{
			Message: "discarded",
		}))
		return reply, nil
	})
	app := runner.Runner{
		Executor: executor,
	}

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, reply, outcome)
}

func TestRunKeepsAppReplyWhenCleanupCancelsContext(t *testing.T) {
	prepared := preparedInvocation(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reply := domain.Outcome{
		Status:  domain.RunOK,
		Request: domain.RequestAnswered,
		Message: "done",
	}
	executor := executorFunc(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		defer cancel()
		return reply, nil
	})
	app := runner.Runner{
		Executor: executor,
	}

	outcome, err := app.Run(ctx, prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, reply, outcome)
	assert.ErrorIs(t, ctx.Err(), context.Canceled)
}

func TestRunClassifiesLocalFailuresAndRetainsRequestState(t *testing.T) {
	prepared := preparedInvocation(t)
	cause := errors.New("exchange failed")
	cases := []struct {
		name         string
		request      domain.RequestState
		disconnected bool
		status       domain.RunStatus
	}{
		{
			"setup failure",
			domain.RequestNotSent,
			false,
			domain.RunTransportFailed,
		},
		{
			"protocol failure",
			domain.RequestUnanswered,
			false,
			domain.RunTransportFailed,
		},
		{
			"disconnect before dispatch",
			domain.RequestNotSent,
			true,
			domain.RunDisconnected,
		},
		{
			"disconnect after dispatch",
			domain.RequestUnanswered,
			true,
			domain.RunDisconnected,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			executor := executorFunc(func(
				ctx context.Context,
				invocation domain.PreparedInvocation,
				onLog func(log domain.Log) error,
			) (domain.Outcome, *runner.ExecutionFailure) {
				return domain.Outcome{}, &runner.ExecutionFailure{
					Cause:        cause,
					Request:      tc.request,
					Disconnected: tc.disconnected,
				}
			})
			app := runner.Runner{
				Executor: executor,
			}

			outcome, err := app.Run(context.Background(), prepared, nil)

			require.NoError(t, err)
			assert.Equal(t, domain.Outcome{
				Status:  tc.status,
				Request: tc.request,
				Message: "exchange failed",
				Cause:   cause,
			}, outcome)
		})
	}
}

func TestRunCancellationWinsDisconnectAfterDispatch(t *testing.T) {
	prepared := preparedInvocation(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	executor := executorFunc(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		cancel()
		return domain.Outcome{}, &runner.ExecutionFailure{
			Cause:        errors.New("peer closed"),
			Request:      domain.RequestUnanswered,
			Disconnected: true,
		}
	})
	app := runner.Runner{
		Executor: executor,
	}

	outcome, err := app.Run(ctx, prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunCanceled,
		Request: domain.RequestUnanswered,
		Message: "context canceled",
		Cause:   context.Canceled,
	}, outcome)
}

func TestRunRetainsContextualCancellationCause(t *testing.T) {
	prepared := preparedInvocation(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cause := fmt.Errorf("read reply: %w", context.Canceled)
	executor := executorFunc(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		cancel()
		return domain.Outcome{}, &runner.ExecutionFailure{
			Cause:   cause,
			Request: domain.RequestNotSent,
		}
	})
	app := runner.Runner{
		Executor: executor,
	}

	outcome, err := app.Run(ctx, prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunCanceled,
		Request: domain.RequestNotSent,
		Message: "read reply: context canceled",
		Cause:   cause,
	}, outcome)
}

func TestRunCancellationInCallbackStopsFurtherDelivery(t *testing.T) {
	prepared := preparedInvocation(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	executor := executorFunc(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		require.NoError(t, onLog(domain.Log{
			Message: "first",
		}))
		err := onLog(domain.Log{
			Message: "second",
		})
		require.ErrorIs(t, err, context.Canceled)
		return domain.Outcome{}, &runner.ExecutionFailure{
			Cause:   err,
			Request: domain.RequestUnanswered,
		}
	})
	var logs []domain.Log
	app := runner.Runner{
		Executor: executor,
	}

	outcome, err := app.Run(ctx, prepared, func(event domain.Event) error {
		log := event.(domain.Log)
		logs = append(logs, log)
		cancel()
		return nil
	})

	require.NoError(t, err)
	assert.Equal(t, []domain.Log{
		{
			Message: "first",
		},
	}, logs)
	assert.Equal(t, domain.RunCanceled, outcome.Status)
	assert.Equal(t, domain.RequestUnanswered, outcome.Request)
	assert.ErrorIs(t, outcome.Cause, context.Canceled)
}

func TestRunCallbackFailureWinsCleanupCancellation(t *testing.T) {
	prepared := preparedInvocation(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sinkError := errors.New("log sink closed")
	cause := fmt.Errorf("read reply: %w", context.Canceled)
	executor := executorFunc(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		err := onLog(domain.Log{
			Message: "first",
		})
		require.ErrorIs(t, err, sinkError)
		cancel()
		return domain.Outcome{}, &runner.ExecutionFailure{
			Cause:   cause,
			Request: domain.RequestUnanswered,
		}
	})
	var logs []domain.Log
	app := runner.Runner{
		Executor: executor,
	}

	outcome, err := app.Run(ctx, prepared, func(event domain.Event) error {
		log := event.(domain.Log)
		logs = append(logs, log)
		return sinkError
	})

	require.NoError(t, err)
	assert.Equal(t, []domain.Log{
		{
			Message: "first",
		},
	}, logs)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunDeliveryFailed,
		Request: domain.RequestUnanswered,
		Message: "log sink closed",
		Cause:   sinkError,
	}, outcome)
	assert.ErrorIs(t, outcome.Cause, sinkError)
}

func TestRunExpiredDeadlineDoesNotDispatch(t *testing.T) {
	prepared := preparedInvocation(t)
	ctx, cancel := context.WithDeadline(context.Background(), time.Time{})
	defer cancel()
	executor := executorFunc(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		t.Fatal("expired invocation reached executor")
		return domain.Outcome{}, nil
	})
	app := runner.Runner{
		Executor: executor,
	}

	outcome, err := app.Run(ctx, prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunCanceled,
		Request: domain.RequestNotSent,
		Message: "context deadline exceeded",
		Cause:   context.DeadlineExceeded,
	}, outcome)
}

func TestRunCallbackFailureStopsDelivery(t *testing.T) {
	prepared := preparedInvocation(t)
	sinkError := errors.New("log sink closed")
	executor := executorFunc(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		err := onLog(domain.Log{
			Message: "first",
		})
		require.ErrorIs(t, err, sinkError)
		return domain.Outcome{}, &runner.ExecutionFailure{
			Cause:   fmt.Errorf("read reply: %w", err),
			Request: domain.RequestUnanswered,
		}
	})
	var logs []domain.Log
	app := runner.Runner{
		Executor: executor,
	}

	outcome, err := app.Run(context.Background(), prepared, func(event domain.Event) error {
		log := event.(domain.Log)
		logs = append(logs, log)
		return sinkError
	})

	require.NoError(t, err)
	assert.Equal(t, []domain.Log{
		{
			Message: "first",
		},
	}, logs)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunDeliveryFailed,
		Request: domain.RequestUnanswered,
		Message: "log sink closed",
		Cause:   sinkError,
	}, outcome)
}

func TestRunCancellationStopsDiscardedLogs(t *testing.T) {
	prepared := preparedInvocation(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	executor := executorFunc(func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		cancel()
		err := onLog(domain.Log{
			Message: "buffered",
		})
		require.ErrorIs(t, err, context.Canceled)
		return domain.Outcome{}, &runner.ExecutionFailure{
			Cause:   err,
			Request: domain.RequestUnanswered,
		}
	})
	app := runner.Runner{
		Executor: executor,
	}

	outcome, err := app.Run(ctx, prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunCanceled,
		Request: domain.RequestUnanswered,
		Message: "context canceled",
		Cause:   context.Canceled,
	}, outcome)
}

func TestConfigurationFailurePreventsCatalogAccess(t *testing.T) {
	client := actionClient(t, "inspect")
	client.forbidDescribe = true
	var called domain.Target
	failure := errors.New("configuration source failure")
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			called = target
			return runner.LocalCapabilities{}, failure
		},
	}

	prepared, err := app.Prepare(context.Background(), domain.Invocation{
		Name: "inspect",
	}, nil)

	assert.ErrorIs(t, err, failure)
	assert.False(t, prepared.Valid())
	assert.Equal(t, domain.Target{
		Serial:  "phone",
		Package: "com.example.app",
	}, called)
}

func TestPreparationReportsUnqualifiedKindCollision(t *testing.T) {
	client := actionClient(t, "inspect")
	action := client.catalog.All()[0]
	recipe := capabilityDefinition(t, domain.RecipeKind, "inspect")
	local := capabilityCatalog(t, recipe)
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{
				Catalog: local,
			}, nil
		},
	}

	prepared, err := app.Prepare(context.Background(), domain.Invocation{
		Name: "inspect",
	}, nil)

	var lookup *runner.LookupError
	require.ErrorAs(t, err, &lookup)
	assert.Equal(t, domain.Target{
		Serial:  "phone",
		Package: "com.example.app",
	}, lookup.Target)
	assert.Equal(t, &domain.CatalogError{
		Code: domain.AmbiguousCatalogCapability,
		Name: "inspect",
		Candidates: []domain.CapabilityID{
			action.ID(),
			recipe.ID(),
		},
	}, lookup.Cause)
	assert.Equal(t, runner.PreparedInvocation{}, prepared)
}

func TestPreparationSelectsExplicitActionFromKindCollision(t *testing.T) {
	client := actionClient(t, "inspect")
	action := client.catalog.All()[0]
	recipe := capabilityDefinition(t, domain.RecipeKind, "inspect")
	local := capabilityCatalog(t, recipe)
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{
				Catalog: local,
			}, nil
		},
	}

	prepared, err := app.Prepare(context.Background(), domain.Invocation{
		Name: "inspect",
		Kind: domain.ActionKind,
	}, nil)

	require.NoError(t, err)
	assert.True(t, prepared.Valid())
	assert.Equal(t, action.ID(), prepared.Invocation().Capability().ID())
}

func TestPreparationAcceptsRecipe(t *testing.T) {
	client := actionClient(t, "inspect")
	recipe := capabilityDefinition(t, domain.RecipeKind, "setup")
	local := capabilityCatalog(t, recipe)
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
		Kind: domain.RecipeKind,
	}, nil)

	require.NoError(t, err)
	assert.Equal(t, recipe.ID(), prepared.Invocation().Capability().ID())
}

func TestPreparationRejectsInvalidKindBeforeDiscovery(t *testing.T) {
	client := actionClient(t, "inspect")
	client.forbidDiscovery = true
	app := runner.Runner{
		Catalog: client,
	}
	request := domain.Invocation{
		Name: "inspect",
		Kind: "unsupported",
	}

	prepared, err := app.Prepare(context.Background(), request, nil)

	var problem *domain.CapabilityError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, domain.InvalidCapabilityID, problem.Code)
	assert.Equal(t, "kind", problem.Field)
	assert.Equal(t, domain.CapabilityKind("unsupported"), problem.Kind)
	assert.Equal(t, runner.PreparedInvocation{}, prepared)
}

func TestSelectDoesNotLoadLocalCatalog(t *testing.T) {
	client := actionClient(t, "inspect")
	client.forbidDescribe = true
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			t.Fatal("selection loaded local catalog")
			return runner.LocalCapabilities{}, nil
		},
	}

	target, err := app.Select(context.Background(), "", "")

	require.NoError(t, err)
	assert.Equal(t, domain.Target{
		Serial:  "phone",
		Package: "com.example.app",
	}, target)
}

func TestDescribePreservesAppThenLocalDeclarationOrder(t *testing.T) {
	client := actionClient(t, "inspect")
	client.appVersion = "2.4.0"
	action := client.catalog.All()[0]
	first := capabilityDefinition(t, domain.RecipeKind, "setup")
	second := capabilityDefinition(t, domain.RecipeKind, "cleanup")
	local := capabilityCatalog(t, first, second)
	target := domain.Target{
		Serial:  "phone",
		Package: "com.example.app",
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(localContext context.Context, localTarget domain.Target) (runner.LocalCapabilities, error) {
			assert.Same(t, ctx, localContext)
			assert.Equal(t, target, localTarget)
			return runner.LocalCapabilities{
				Catalog: local,
			}, nil
		},
	}

	description, err := app.Describe(ctx, target)

	require.NoError(t, err)
	assert.Equal(t, []domain.Capability{
		action,
		first,
		second,
	}, description.Catalog.All())
	assert.Equal(t, "2.4.0", description.AppVersion)
}

func TestDescribeRejectsSharedDuplicateIdentity(t *testing.T) {
	client := actionClient(t, "inspect")
	client.appVersion = "2.4.0"
	action := client.catalog.All()[0]
	duplicate := capabilityDefinition(t, domain.ActionKind, "inspect")
	local := capabilityCatalog(t, duplicate)
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{
				Catalog: local,
			}, nil
		},
	}

	description, err := app.Describe(context.Background(), domain.Target{
		Serial:  "phone",
		Package: "com.example.app",
	})

	var problem *domain.CatalogError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, &domain.CatalogError{
		Code: domain.DuplicateCatalogCapability,
		ID:   action.ID(),
		Sources: []string{
			"com.example.app",
			"example",
		},
	}, problem)
	assert.Equal(t, runner.Description{}, description)
}

func TestDescribeLocalFailurePreventsAppCatalogAccess(t *testing.T) {
	client := actionClient(t, "inspect")
	client.forbidDescribe = true
	failure := errors.New("broken recipe declaration")
	local := capabilityCatalog(t, capabilityDefinition(t, domain.RecipeKind, "setup"))
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{
				Catalog: local,
			}, failure
		},
	}

	description, err := app.Describe(context.Background(), domain.Target{
		Serial:  "phone",
		Package: "com.example.app",
	})

	assert.ErrorIs(t, err, failure)
	assert.Equal(t, runner.Description{}, description)
}

func TestDescribeAppFailureReturnsEmptyCatalog(t *testing.T) {
	client := actionClient(t, "inspect")
	failure := errors.New("app catalog disconnected")
	client.describeError = failure
	local := capabilityCatalog(t, capabilityDefinition(t, domain.RecipeKind, "setup"))
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{
				Catalog: local,
			}, nil
		},
	}

	description, err := app.Describe(context.Background(), domain.Target{
		Serial:  "phone",
		Package: "com.example.app",
	})

	assert.ErrorIs(t, err, failure)
	assert.Equal(t, runner.Description{}, description)
}

func TestExplicitActionPreparationIgnoresLocalCatalogFailure(t *testing.T) {
	client := actionClient(t, "inspect")
	loaded := false
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			loaded = true
			return runner.LocalCapabilities{}, errors.New("broken recipe declaration")
		},
	}

	prepared, err := app.Prepare(context.Background(), domain.Invocation{
		Name: "inspect",
		Kind: domain.ActionKind,
	}, nil)

	require.NoError(t, err)
	assert.False(t, loaded)
	assert.True(t, prepared.Valid())
	assert.Equal(t, client.catalog.All()[0], prepared.Invocation().Capability())
}

func TestExplicitRecipePreparationRejectsLocalCatalogFailure(t *testing.T) {
	client := actionClient(t, "inspect")
	client.forbidDescribe = true
	failure := errors.New("broken recipe declaration")
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			return runner.LocalCapabilities{}, failure
		},
	}

	prepared, err := app.Prepare(context.Background(), domain.Invocation{
		Name: "setup",
		Kind: domain.RecipeKind,
	}, nil)

	assert.ErrorIs(t, err, failure)
	assert.Equal(t, runner.PreparedInvocation{}, prepared)
}

func TestDescribeActionsIgnoresLocalCatalogFailure(t *testing.T) {
	client := actionClient(t, "inspect")
	client.appVersion = "2.4.0"
	loaded := false
	app := runner.Runner{
		Catalog: client,
		LocalCatalog: func(ctx context.Context, target domain.Target) (runner.LocalCapabilities, error) {
			loaded = true
			return runner.LocalCapabilities{}, errors.New("broken recipe declaration")
		},
	}

	description, err := app.DescribeActions(context.Background(), domain.Target{
		Serial:  "phone",
		Package: "com.example.app",
	})

	require.NoError(t, err)
	assert.False(t, loaded)
	assert.Equal(t, client.catalog.All(), description.Catalog.All())
	assert.Equal(t, "2.4.0", description.AppVersion)
}
