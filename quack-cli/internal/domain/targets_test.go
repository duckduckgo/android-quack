package domain_test

import (
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSelectTargetUsesOnlyReadyDiscoveredApps(t *testing.T) {
	devices := []domain.Device{
		{
			Serial: "locked",
			State:  domain.DeviceUnauthorized,
		},
		{
			Serial: "ready",
			State:  domain.DeviceReady,
			Packages: []string{
				"com.example.debug",
			},
		},
	}

	target, err := domain.SelectTarget(devices, "", "")

	require.NoError(t, err)
	assert.Equal(t, domain.Target{
		Serial:  "ready",
		Package: "com.example.debug",
	}, target)
}

func TestSelectTargetFiltersDeviceAndApp(t *testing.T) {
	devices := []domain.Device{
		{
			Serial: "first",
			State:  domain.DeviceReady,
			Packages: []string{
				"com.example.one",
				"com.example.two",
			},
		},
		{
			Serial: "second",
			State:  domain.DeviceReady,
			Packages: []string{
				"com.example.one",
				"com.example.two",
			},
		},
	}

	target, err := domain.SelectTarget(devices, "second", "com.example.two")

	require.NoError(t, err)
	assert.Equal(t, domain.Target{
		Serial:  "second",
		Package: "com.example.two",
	}, target)
}

func TestSelectTargetReportsAmbiguousCandidates(t *testing.T) {
	devices := []domain.Device{
		{
			Serial: "ready",
			State:  domain.DeviceReady,
			Packages: []string{
				"com.example.one",
				"com.example.two",
			},
		},
	}
	want := []domain.Target{
		{
			Serial:  "ready",
			Package: "com.example.one",
		},
		{
			Serial:  "ready",
			Package: "com.example.two",
		},
	}

	target, err := domain.SelectTarget(devices, "ready", "")

	var problem *domain.TargetError
	require.ErrorAs(t, err, &problem)
	assert.Empty(t, target)
	assert.Equal(t, domain.AmbiguousTarget, problem.Code)
	assert.Equal(t, "ready", problem.Serial)
	assert.Equal(t, want, problem.Candidates)
	assert.Equal(t, devices, problem.Devices)
}

func TestSelectTargetReportsNoMatchingTarget(t *testing.T) {
	devices := []domain.Device{
		{
			Serial: "ready",
			State:  domain.DeviceReady,
			Packages: []string{
				"com.example.one",
			},
		},
		{
			Serial: "offline",
			State:  domain.DeviceOffline,
		},
	}
	cases := []struct {
		name   string
		serial string
		pkg    string
	}{
		{
			"unknown device",
			"missing",
			"",
		},
		{
			"undiscovered app",
			"ready",
			"com.example.missing",
		},
		{
			"missing app with unrelated offline device",
			"",
			"com.example.missing",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target, err := domain.SelectTarget(devices, tc.serial, tc.pkg)

			var problem *domain.TargetError
			require.ErrorAs(t, err, &problem)
			assert.Empty(t, target)
			assert.Equal(t, domain.NoTarget, problem.Code)
			assert.Equal(t, tc.serial, problem.Serial)
			assert.Equal(t, tc.pkg, problem.Package)
			assert.Equal(t, devices, problem.Devices)
			assert.Empty(t, problem.Candidates)
		})
	}
}

func TestSelectTargetReportsNoConnectedDevices(t *testing.T) {
	target, err := domain.SelectTarget(nil, "", "")

	var problem *domain.TargetError
	require.ErrorAs(t, err, &problem)
	assert.Empty(t, target)
	assert.Equal(t, domain.NoTarget, problem.Code)
	assert.Empty(t, problem.Devices)
}

func TestSelectTargetReportsUnavailableDeviceStates(t *testing.T) {
	devices := []domain.Device{
		{
			Serial: "offline",
			State:  domain.DeviceOffline,
		},
		{
			Serial: "locked",
			State:  domain.DeviceUnauthorized,
		},
	}
	cases := []string{
		"",
		"offline",
		"locked",
	}
	for _, serial := range cases {
		t.Run("serial="+serial, func(t *testing.T) {
			target, err := domain.SelectTarget(devices, serial, "")

			var problem *domain.TargetError
			require.ErrorAs(t, err, &problem)
			assert.Empty(t, target)
			assert.Equal(t, domain.UnavailableTarget, problem.Code)
			assert.Equal(t, devices, problem.Devices)
		})
	}
}

func TestSelectionProblemOwnsItsDiscoverySnapshot(t *testing.T) {
	devices := []domain.Device{
		{
			Serial: "ready",
			State:  domain.DeviceReady,
			Packages: []string{
				"com.example.one",
				"com.example.two",
			},
		},
	}
	_, err := domain.SelectTarget(devices, "", "")
	var problem *domain.TargetError
	require.ErrorAs(t, err, &problem)

	problem.Devices[0].Packages[0] = "com.changed"
	problem.Devices[0].Serial = "changed"

	assert.Equal(t, []domain.Device{
		{
			Serial: "ready",
			State:  domain.DeviceReady,
			Packages: []string{
				"com.example.one",
				"com.example.two",
			},
		},
	}, devices)
}

func TestNonreadyStatesNeverSelectDiscoveredPackages(t *testing.T) {
	states := []domain.DeviceState{
		domain.DeviceOffline,
		domain.DeviceUnauthorized,
		domain.DeviceUnavailable,
		"",
		"future",
	}
	for _, state := range states {
		t.Run(string(state), func(t *testing.T) {
			devices := []domain.Device{
				{
					Serial: "phone",
					State:  state,
					Packages: []string{
						"app",
					},
				},
			}

			target, err := domain.SelectTarget(devices, "phone", "app")

			var problem *domain.TargetError
			require.ErrorAs(t, err, &problem)
			assert.Equal(t, domain.UnavailableTarget, problem.Code)
			assert.Empty(t, target)
			assert.Empty(t, problem.Candidates)
			assert.Equal(t, devices, problem.Devices)
		})
	}
}

func TestDeviceSelectionUsesExplicitSerialBeforeEnvironment(t *testing.T) {
	devices := []domain.Device{
		{
			Serial: "explicit",
			State:  domain.DeviceReady,
			Packages: []string{
				"com.example.app",
			},
		},
		{
			Serial: "environment",
			State:  domain.DeviceReady,
			Packages: []string{
				"com.example.app",
			},
		},
	}
	cases := []struct {
		name        string
		serial      string
		environment string
		want        string
	}{
		{
			"explicit wins",
			"explicit",
			"environment",
			"explicit",
		},
		{
			"environment fallback",
			"",
			"environment",
			"environment",
		},
		{
			"empty environment permits discovery",
			"explicit",
			"",
			"explicit",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target, err := domain.SelectTargetWithFallback(devices, tc.serial, "", domain.DeviceFilter{
				Serial: tc.environment,
				Source: "device environment",
			})

			require.NoError(t, err)
			assert.Equal(t, domain.Target{
				Serial:  tc.want,
				Package: "com.example.app",
			}, target)
		})
	}
}

func TestEnvironmentSelectionFailureRetainsSourceAndDoesNotFallback(t *testing.T) {
	devices := []domain.Device{
		{
			Serial: "ready",
			State:  domain.DeviceReady,
			Packages: []string{
				"com.example.app",
			},
		},
	}

	_, err := domain.SelectTargetWithFallback(devices, "", "", domain.DeviceFilter{
		Serial: "missing",
		Source: "device environment",
	})

	var problem *domain.TargetError
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, domain.NoTarget, problem.Code)
	assert.Equal(t, "missing", problem.Serial)
	assert.Equal(t, "device environment", problem.SerialSource)
	assert.Empty(t, problem.Candidates)
}
