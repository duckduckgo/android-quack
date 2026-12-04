package domain

import (
	"fmt"
	"slices"
)

// DeviceState describes whether Quack can discover apps on a device.
// Only DeviceReady permits selection. Zero and unsupported states are nonready.
type DeviceState string

const (
	// DeviceReady means the device is available for discovery and selection.
	DeviceReady DeviceState = "ready"
	// DeviceOffline means the device is known but disconnected.
	DeviceOffline DeviceState = "offline"
	// DeviceUnauthorized means the host lacks device authorization.
	DeviceUnauthorized DeviceState = "unauthorized"
	// DeviceUnavailable means the device cannot currently serve Quack requests.
	DeviceUnavailable DeviceState = "unavailable"
)

// Device contains discovery facts. Model and Packages describe ready devices.
// Problem explains why discovery could not query a device that was otherwise
// available; such a device is not ready. Status is the adapter's own word for a
// nonready state that DeviceState does not model, such as "recovery", for
// people to read. Its zero value is nonready. The creator owns Packages;
// SelectTarget copies collections retained in a selection error.
type Device struct {
	Serial   string
	State    DeviceState
	Status   string
	Model    string
	Packages []string
	Problem  string
}

// Target identifies an app on one device. Its zero value is incomplete.
// NewPreparedInvocation validates identity; adapters validate platform syntax.
type Target struct {
	Serial  string
	Package string
}

// TargetErrorCode identifies why discovery did not select one target. Callers
// branch on it; troubleshooting text keys off it.
type TargetErrorCode string

const (
	// AdbMissing reports that the device bridge executable could not be found.
	AdbMissing TargetErrorCode = "adb_missing"
	// AdbFailed reports that the device bridge could not list devices.
	AdbFailed TargetErrorCode = "adb_failed"
	// NoDevices reports that discovery found no devices at all.
	NoDevices TargetErrorCode = "no_devices"
	// UnauthorizedDevice reports a device whose host lacks authorization.
	UnauthorizedDevice TargetErrorCode = "device_unauthorized"
	// OfflineDevice reports a known but disconnected device.
	OfflineDevice TargetErrorCode = "device_offline"
	// FailedDeviceQuery reports a device that discovery could not query.
	FailedDeviceQuery TargetErrorCode = "device_query_failed"
	// NoApp reports a ready device with no app that registers Quack.
	NoApp TargetErrorCode = "no_app"
	// NoTarget reports that the device or app filter excluded every target.
	NoTarget TargetErrorCode = "no_target"
	// AmbiguousTarget reports multiple matching targets.
	AmbiguousTarget TargetErrorCode = "ambiguous_target"
)

// blockerOrder ranks device blockers by the order a user should fix them.
// SelectTarget breaks ties between equally common blockers with it. NoTarget is
// absent because an app filter mismatch outranks every device blocker.
var blockerOrder = []TargetErrorCode{
	UnauthorizedDevice,
	OfflineDevice,
	FailedDeviceQuery,
	NoApp,
}

// Blocker reports why the device offers no app matching pkg, or "" when it
// offers one. Empty pkg matches any app. Nonready states other than offline and
// unauthorized, including zero and unsupported states, report FailedDeviceQuery.
func (d Device) Blocker(pkg string) TargetErrorCode {
	switch d.State {
	case DeviceReady:
	case DeviceUnauthorized:
		return UnauthorizedDevice
	case DeviceOffline:
		return OfflineDevice
	default:
		return FailedDeviceQuery
	}
	if len(d.Packages) == 0 {
		return NoApp
	}
	if pkg == "" || slices.Contains(d.Packages, pkg) {
		return ""
	}
	return NoTarget
}

// TargetError contains the requested filters, matching ready targets, and the
// discovery snapshot. SerialSource identifies an adapter-supplied filter source
// when fallback selection is used. Cause retains the adapter failure behind
// AdbMissing and AdbFailed. Its slices belong to the caller, independently of
// input.
type TargetError struct {
	Code         TargetErrorCode
	Serial       string
	Package      string
	SerialSource string
	Candidates   []Target
	Devices      []Device
	Cause        error
}

// Error describes a selection failure without adapter-specific instructions.
// A failure with a Cause reads as the cause, so errors that wrap it keep the
// adapter's text.
func (e *TargetError) Error() string {
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return fmt.Sprintf("%s: device %q app %q", e.Code, e.Serial, e.Package)
}

// Unwrap returns the adapter failure, if any.
func (e *TargetError) Unwrap() error {
	return e.Cause
}

// Blocked returns the devices that match the serial filter and are blocked by
// the error's code, in discovery order. It is empty for codes that do not
// describe a device.
func (e *TargetError) Blocked() []Device {
	var blocked []Device
	for _, device := range e.Devices {
		if e.Serial != "" && e.Serial != device.Serial {
			continue
		}
		if device.Blocker(e.Package) == e.Code {
			blocked = append(blocked, device)
		}
	}
	return blocked
}

// SelectTarget selects exactly one discovered app on a device whose state is
// DeviceReady. Empty serial and pkg omit their respective filters. Other values
// match exactly; they never invent an app absent from discovery. Failures return
// a TargetError and an empty target. With no devices the code is NoDevices. The
// code is NoTarget when the serial filter matches no device, or when the app
// filter excludes the apps of any matching ready device, because a filter typo
// is the likeliest mistake then. Otherwise the code is the most common Blocker
// among matching devices, with ties broken in fix order: UnauthorizedDevice,
// OfflineDevice, FailedDeviceQuery, NoApp.
// This function reads no environmental state. Do not mutate devices or their
// package slices during selection.
func SelectTarget(devices []Device, serial string, pkg string) (Target, error) {
	problem := &TargetError{
		Serial:  serial,
		Package: pkg,
	}
	matched := false
	blockers := map[TargetErrorCode]int{}
	for _, device := range devices {
		copy := device
		copy.Packages = slices.Clone(device.Packages)
		problem.Devices = append(problem.Devices, copy)
		if serial != "" && serial != device.Serial {
			continue
		}
		matched = true
		if blocker := device.Blocker(pkg); blocker != "" {
			blockers[blocker]++
			continue
		}
		for _, candidate := range device.Packages {
			if pkg == "" || pkg == candidate {
				problem.Candidates = append(problem.Candidates, Target{
					Serial:  device.Serial,
					Package: candidate,
				})
			}
		}
	}
	switch {
	case len(problem.Candidates) == 1:
		return problem.Candidates[0], nil
	case len(problem.Candidates) > 1:
		problem.Code = AmbiguousTarget
	case len(devices) == 0:
		problem.Code = NoDevices
	case !matched || blockers[NoTarget] > 0:
		problem.Code = NoTarget
	default:
		for _, blocker := range blockerOrder {
			if blockers[blocker] > blockers[problem.Code] {
				problem.Code = blocker
			}
		}
	}
	return Target{}, problem
}

// ExplicitDeviceSource is the SerialSource of a serial the caller passed to
// SelectTargetWithFallback directly.
const ExplicitDeviceSource = "explicit device"

// DeviceFilter supplies a serial and its source label from an input adapter.
// Empty Serial omits the filter. Source is diagnostic provenance.
type DeviceFilter struct {
	Serial string
	Source string
}

// SelectTargetWithFallback applies an explicit serial before a supplied fallback
// filter, then selects a discovered target. An invalid selected filter never
// falls back to another device. Failures retain the serial filter's source.
func SelectTargetWithFallback(devices []Device, serial string, pkg string, fallback DeviceFilter) (Target, error) {
	source := ExplicitDeviceSource
	if serial == "" {
		serial = fallback.Serial
		source = fallback.Source
	}
	if serial == "" {
		source = ""
	}
	target, err := SelectTarget(devices, serial, pkg)
	if problem, ok := err.(*TargetError); ok {
		problem.SerialSource = source
	}
	return target, err
}
