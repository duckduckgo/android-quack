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
	for _, serial := range []string{"", "phone"} {
		t.Run("serial="+serial, func(t *testing.T) {
			target, err := domain.SelectTarget(nil, serial, "")

			var problem *domain.TargetError
			require.ErrorAs(t, err, &problem)
			assert.Empty(t, target)
			assert.Equal(t, domain.NoDevices, problem.Code)
			assert.Empty(t, problem.Devices)
		})
	}
}

func TestSelectTargetNamesTheCommonestBlocker(t *testing.T) {
	ready := func(serial string, packages ...string) domain.Device {
		return domain.Device{Serial: serial, State: domain.DeviceReady, Packages: packages}
	}
	unauthorized := domain.Device{Serial: "locked", State: domain.DeviceUnauthorized}
	offline := domain.Device{Serial: "asleep", State: domain.DeviceOffline}
	failed := domain.Device{Serial: "broken", State: domain.DeviceUnavailable, Problem: "android discover apps: boom"}
	cases := []struct {
		name    string
		devices []domain.Device
		serial  string
		pkg     string
		want    domain.TargetErrorCode
		blocked []string
	}{
		{"unauthorized", []domain.Device{unauthorized}, "", "", domain.UnauthorizedDevice, []string{"locked"}},
		{"offline", []domain.Device{offline}, "", "", domain.OfflineDevice, []string{"asleep"}},
		{"query failed", []domain.Device{failed}, "", "", domain.FailedDeviceQuery, []string{"broken"}},
		{"no app", []domain.Device{ready("emulator")}, "", "", domain.NoApp, []string{"emulator"}},
		{"no app outranks an app filter", []domain.Device{ready("emulator")}, "", "com.example.app", domain.NoApp, []string{"emulator"}},
		{
			"most common blocker wins",
			[]domain.Device{unauthorized, ready("one"), ready("two")},
			"", "",
			domain.NoApp,
			[]string{"one", "two"},
		},
		{
			"ties break unauthorized first",
			[]domain.Device{ready("emulator"), failed, offline, unauthorized},
			"", "",
			domain.UnauthorizedDevice,
			[]string{"locked"},
		},
		{
			"ties break offline before query failure",
			[]domain.Device{ready("emulator"), failed, offline},
			"", "",
			domain.OfflineDevice,
			[]string{"asleep"},
		},
		{
			"ties break query failure before no app",
			[]domain.Device{ready("emulator"), failed},
			"", "",
			domain.FailedDeviceQuery,
			[]string{"broken"},
		},
		{
			"an app filter mismatch outranks a blocked device",
			[]domain.Device{ready("phone", "com.example.one"), offline},
			"", "com.example.missing",
			domain.NoTarget,
			[]string{"phone"},
		},
		{
			"an app filter mismatch outranks more common blockers",
			[]domain.Device{ready("phone", "com.example.debug"), ready("bare"), unauthorized, unauthorized},
			"", "com.example.debgu",
			domain.NoTarget,
			[]string{"phone"},
		},
		{
			"a device filter naming a blocked device reports its blocker",
			[]domain.Device{unauthorized, ready("phone", "com.example.one")},
			"locked", "",
			domain.UnauthorizedDevice,
			[]string{"locked"},
		},
		{
			"device filter ignores other devices",
			[]domain.Device{unauthorized, unauthorized, ready("emulator")},
			"emulator", "",
			domain.NoApp,
			[]string{"emulator"},
		},
		{
			"app filter excludes every app",
			[]domain.Device{ready("phone", "com.example.one")},
			"", "com.example.missing",
			domain.NoTarget,
			[]string{"phone"},
		},
		{
			"device filter matches nothing",
			[]domain.Device{ready("phone", "com.example.one"), unauthorized},
			"missing", "",
			domain.NoTarget,
			nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target, err := domain.SelectTarget(tc.devices, tc.serial, tc.pkg)

			var problem *domain.TargetError
			require.ErrorAs(t, err, &problem)
			assert.Empty(t, target)
			assert.Equal(t, tc.want, problem.Code)
			var blocked []string
			for _, device := range problem.Blocked() {
				blocked = append(blocked, device.Serial)
			}
			assert.Equal(t, tc.blocked, blocked)
			assert.Equal(t, tc.devices, problem.Devices)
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
	states := map[domain.DeviceState]domain.TargetErrorCode{
		domain.DeviceOffline:      domain.OfflineDevice,
		domain.DeviceUnauthorized: domain.UnauthorizedDevice,
		domain.DeviceUnavailable:  domain.FailedDeviceQuery,
		"":                        domain.FailedDeviceQuery,
		"future":                  domain.FailedDeviceQuery,
	}
	for state, code := range states {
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
			assert.Equal(t, code, problem.Code)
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
