package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/require"
)

func actionCatalog(t *testing.T) domain.Catalog {
	t.Helper()
	id, err := domain.NewCapabilityID(domain.ActionKind, "inspect")
	require.NoError(t, err)
	action, err := domain.NewCapability(domain.CapabilitySpec{
		ID:     id,
		Source: "com.example.debug",
	})
	require.NoError(t, err)
	catalog, err := domain.NewCatalog([]domain.Capability{
		action,
	})
	require.NoError(t, err)
	return catalog
}

type actionClient struct {
	executed         bool
	catalog          domain.Catalog
	outcome          domain.Outcome
	cancel           context.CancelFunc
	duration         time.Duration
	describeDuration time.Duration
}

func (c *actionClient) Discover(ctx context.Context) ([]domain.Device, error) {
	return []domain.Device{
		{
			Serial: "phone",
			State:  domain.DeviceReady,
			Packages: []string{
				"com.example.debug",
			},
		},
	}, nil
}

func (c *actionClient) Describe(ctx context.Context, target domain.Target) (runner.Description, error) {
	select {
	case <-time.After(c.describeDuration):
		return runner.Description{Catalog: c.catalog}, nil
	case <-ctx.Done():
		return runner.Description{}, ctx.Err()
	}
}

func (c *actionClient) Execute(
	ctx context.Context,
	invocation domain.PreparedInvocation,
	onLog func(log domain.Log) error,
) (domain.Outcome, *runner.ExecutionFailure) {
	c.executed = true
	if err := onLog(domain.Log{
		Message: "started",
		Data:    json.RawMessage(`1.000000000000000001e-20`),
	}); err != nil {
		return domain.Outcome{}, &runner.ExecutionFailure{
			Cause:   err,
			Request: domain.RequestUnanswered,
		}
	}
	select {
	case <-time.After(c.duration):
	case <-ctx.Done():
		return domain.Outcome{}, &runner.ExecutionFailure{Cause: ctx.Err(), Request: domain.RequestUnanswered}
	}
	if c.cancel != nil {
		c.cancel()
		return domain.Outcome{}, &runner.ExecutionFailure{
			Cause:   ctx.Err(),
			Request: domain.RequestUnanswered,
		}
	}
	return c.outcome, nil
}

func cliParameter(t *testing.T, spec domain.ParameterSpec) domain.Parameter {
	t.Helper()
	parameter, err := domain.NewParameter(spec)
	require.NoError(t, err)
	return parameter
}

func cliCapability(
	t *testing.T,
	kind domain.CapabilityKind,
	name string,
	description string,
	parameters []domain.Parameter,
) domain.Capability {
	t.Helper()
	id, err := domain.NewCapabilityID(kind, name)
	require.NoError(t, err)
	capability, err := domain.NewCapability(domain.CapabilitySpec{
		ID:          id,
		Description: description,
		Source:      "com.example.debug",
		Parameters:  parameters,
	})
	require.NoError(t, err)
	return capability
}

func mustCommandHelp(t *testing.T, name string) string {
	t.Helper()
	text, ok := commandHelp(name)
	require.True(t, ok)
	return text
}
