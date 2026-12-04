package android

import "github.com/duckduckgo/android-quack/quack-cli/internal/domain"

// SerialEnvironment names Android's host device-selection variable.
const SerialEnvironment = "ANDROID_SERIAL"

// DeviceFallback translates Android's host environment into a default device
// filter. Shared selection applies an explicit device before this fallback.
func DeviceFallback(environment map[string]string) domain.DeviceFilter {
	return domain.DeviceFilter{
		Serial: environment[SerialEnvironment],
		Source: SerialEnvironment,
	}
}

// TargetVariables binds Android's serial expansion to the selected device.
// Environment-bound argument fallback still uses the original host value.
// The returned map belongs to the caller.
func TargetVariables(target domain.Target) map[string]string {
	return map[string]string{
		SerialEnvironment: target.Serial,
	}
}
