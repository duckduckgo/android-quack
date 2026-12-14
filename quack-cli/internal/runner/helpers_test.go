package runner_test

import (
	"context"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/require"
)

type catalogClient struct {
	devices         []domain.Device
	catalog         domain.Catalog
	appVersion      string
	describeError   error
	forbidDiscovery bool
	forbidDescribe  bool
}

func (c catalogClient) Discover(ctx context.Context) ([]domain.Device, error) {
	if c.forbidDiscovery {
		panic("invalid invocation started discovery")
	}
	return c.devices, nil
}

func (c catalogClient) Describe(ctx context.Context, target domain.Target) (runner.Description, error) {
	if c.forbidDescribe {
		panic("configuration failure reached catalog")
	}
	return runner.Description{Catalog: c.catalog, AppVersion: c.appVersion}, c.describeError
}

func actionClient(t *testing.T, name string, specs ...domain.ParameterSpec) catalogClient {
	t.Helper()
	var parameters []domain.Parameter
	for _, spec := range specs {
		parameter, err := domain.NewParameter(spec)
		require.NoError(t, err)
		parameters = append(parameters, parameter)
	}
	id, err := domain.NewCapabilityID(domain.ActionKind, name)
	require.NoError(t, err)
	action, err := domain.NewCapability(domain.CapabilitySpec{
		ID:         id,
		Parameters: parameters,
		Source:     "com.example.app",
	})
	require.NoError(t, err)
	catalog, err := domain.NewCatalog([]domain.Capability{
		action,
	})
	require.NoError(t, err)
	return catalogClient{
		catalog: catalog,
		devices: []domain.Device{
			{
				Serial: "phone",
				State:  domain.DeviceReady,
				Packages: []string{
					"com.example.app",
				},
			},
		},
	}
}

func preparedInvocation(t *testing.T) runner.PreparedInvocation {
	t.Helper()
	app := runner.Runner{
		Catalog: actionClient(t, "app.inspect"),
	}
	prepared, err := app.Prepare(context.Background(), domain.Invocation{
		Name: "app.inspect",
	}, nil)
	require.NoError(t, err)
	return prepared
}

type executorFunc func(
	ctx context.Context,
	invocation domain.PreparedInvocation,
	onLog func(log domain.Log) error,
) (domain.Outcome, *runner.ExecutionFailure)

func (execute executorFunc) Execute(
	ctx context.Context,
	invocation domain.PreparedInvocation,
	onLog func(log domain.Log) error,
) (domain.Outcome, *runner.ExecutionFailure) {
	return execute(ctx, invocation, onLog)
}

func capabilityDefinition(t *testing.T, kind domain.CapabilityKind, name string) domain.Capability {
	t.Helper()
	id, err := domain.NewCapabilityID(kind, name)
	require.NoError(t, err)
	definition, err := domain.NewCapability(domain.CapabilitySpec{
		ID:     id,
		Source: "example",
	})
	require.NoError(t, err)
	return definition
}

func capabilityCatalog(t *testing.T, definitions ...domain.Capability) domain.Catalog {
	t.Helper()
	catalog, err := domain.NewCatalog(definitions)
	require.NoError(t, err)
	return catalog
}

type recipeProgram struct {
	starts  int
	closed  bool
	execute func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		call runner.ActionCall,
		onEvent func(event domain.Event) error,
	) (domain.Outcome, *runner.ExecutionFailure)
}

func (p *recipeProgram) Start(ctx context.Context, environment runner.RecipeEnvironment) (runner.RecipeSession, error) {
	p.starts++
	return p, nil
}
func (p *recipeProgram) Close() error {
	p.closed = true
	return nil
}

func (p *recipeProgram) Execute(
	ctx context.Context,
	invocation domain.PreparedInvocation,
	call runner.ActionCall,
	onEvent func(event domain.Event) error,
) (domain.Outcome, *runner.ExecutionFailure) {
	return p.execute(ctx, invocation, call, onEvent)
}
