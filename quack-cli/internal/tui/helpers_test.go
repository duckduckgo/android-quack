package tui

import (
	"context"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/require"
)

type catalogClient struct {
	appVersion string
	catalog    domain.Catalog
	devices    []domain.Device
}

func (c catalogClient) Discover(ctx context.Context) ([]domain.Device, error) { return c.devices, nil }
func (c catalogClient) Describe(ctx context.Context, target domain.Target) (runner.Description, error) {
	return runner.Description{Catalog: c.catalog, AppVersion: c.appVersion}, nil
}

func capability(t *testing.T, kind domain.CapabilityKind, specs ...domain.ParameterSpec) domain.Capability {
	t.Helper()
	id, err := domain.NewCapabilityID(kind, "debug.inspect")
	require.NoError(t, err)
	var parameters []domain.Parameter
	for _, spec := range specs {
		parameter, err := domain.NewParameter(spec)
		require.NoError(t, err)
		parameters = append(parameters, parameter)
	}
	value, err := domain.NewCapability(domain.CapabilitySpec{ID: id, Source: "test app", Parameters: parameters})
	require.NoError(t, err)
	return value
}

func browser(t *testing.T, value domain.Capability, environment map[string]string) *model {
	t.Helper()
	catalog, err := domain.NewCatalog([]domain.Capability{value})
	require.NoError(t, err)
	app := runner.Runner{Catalog: catalogClient{catalog: catalog, devices: []domain.Device{
		{Serial: "device-1", State: domain.DeviceReady, Packages: []string{"com.example.debug"}},
	}}}
	m := newModel(context.Background(), app, Options{Environment: environment})
	m.target = domain.Target{Serial: "device-1", Package: "com.example.debug"}
	m.catalog = catalog
	m.open(value)
	t.Cleanup(m.invalidate)
	return m
}
