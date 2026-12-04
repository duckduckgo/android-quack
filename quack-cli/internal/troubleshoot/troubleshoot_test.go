package troubleshoot_test

import (
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/troubleshoot"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func selectionProblem(t *testing.T, devices []domain.Device, serial, pkg string, fallback domain.DeviceFilter) *domain.TargetError {
	t.Helper()
	_, err := domain.SelectTargetWithFallback(devices, serial, pkg, fallback)
	var problem *domain.TargetError
	require.ErrorAs(t, err, &problem)
	return problem
}

func TestHeadlineAndAdviceNameTheProblem(t *testing.T) {
	ready := func(serial string, packages ...string) domain.Device {
		return domain.Device{Serial: serial, State: domain.DeviceReady, Packages: packages}
	}
	recovery := func(serial string) domain.Device {
		return domain.Device{Serial: serial, State: domain.DeviceUnavailable, Status: "recovery"}
	}
	failed := domain.Device{Serial: "broken", State: domain.DeviceUnavailable, Problem: "adb: closed"}
	cases := []struct {
		name     string
		devices  []domain.Device
		serial   string
		pkg      string
		fallback domain.DeviceFilter
		headline string
		advice   string
	}{
		{
			name:     "several unauthorized devices",
			devices:  []domain.Device{{Serial: "a", State: domain.DeviceUnauthorized}, {Serial: "b", State: domain.DeviceUnauthorized}},
			headline: "2 devices are unauthorized",
		},
		{
			name:     "several offline devices",
			devices:  []domain.Device{{Serial: "a", State: domain.DeviceOffline}, {Serial: "b", State: domain.DeviceOffline}},
			headline: "2 devices are offline",
		},
		{
			name:     "several devices without apps",
			devices:  []domain.Device{ready("a"), ready("b")},
			headline: "no app with Quack found on 2 devices",
		},
		{
			name:     "one device that is not ready",
			devices:  []domain.Device{recovery("a")},
			headline: "a is not ready",
		},
		{
			name:     "several devices that are not ready",
			devices:  []domain.Device{recovery("a"), recovery("b")},
			headline: "2 devices are not ready",
		},
		{
			name:     "a failed query among unready devices",
			devices:  []domain.Device{recovery("a"), failed},
			headline: "couldn't query 2 devices",
		},
		{
			name:     "app filter mismatch on several devices",
			devices:  []domain.Device{ready("a", "com.example.debug"), ready("b", "com.example.debug")},
			pkg:      "com.example.debgu",
			headline: "no app matches --app com.example.debgu on 2 devices",
			advice:   "check --device, --app and ANDROID_SERIAL against the devices below",
		},
		{
			name:     "explicit device filter",
			devices:  []domain.Device{ready("a", "com.example.debug")},
			serial:   "R58M12345",
			headline: "no device matches --device R58M12345",
			advice:   "check --device, --app and ANDROID_SERIAL against the devices below",
		},
		{
			name:     "environment device filter",
			devices:  []domain.Device{ready("a", "com.example.debug")},
			fallback: domain.DeviceFilter{Serial: "R58M12345", Source: "ANDROID_SERIAL"},
			headline: "no device matches ANDROID_SERIAL=R58M12345",
			advice:   "check --device, --app and ANDROID_SERIAL against the devices below",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			problem := selectionProblem(t, tc.devices, tc.serial, tc.pkg, tc.fallback)

			assert.Equal(t, tc.headline, troubleshoot.Headline(problem))
			assert.Equal(t, tc.advice, troubleshoot.Advice(problem))
		})
	}
}

func TestDeviceFixFitsTheDevice(t *testing.T) {
	cases := []struct {
		name   string
		device domain.Device
		pkg    string
		want   string
	}{
		{
			"unready state",
			domain.Device{Serial: "a", State: domain.DeviceUnavailable, Status: "no permissions (user in plugdev group)"},
			"",
			"wait for it to boot into Android, or check its USB connection and permissions",
		},
		{
			"failed query",
			domain.Device{Serial: "a", State: domain.DeviceUnavailable, Problem: "adb: closed"},
			"",
			"adb: closed",
		},
		{
			"offline",
			domain.Device{Serial: "a", State: domain.DeviceOffline},
			"",
			"reconnect it, or restart adb with adb kill-server",
		},
		{
			"filtered out by app",
			domain.Device{Serial: "a", State: domain.DeviceReady, Packages: []string{"com.example.debug"}},
			"com.example.other",
			"",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, troubleshoot.DeviceFix(tc.device, tc.pkg))
		})
	}
}
