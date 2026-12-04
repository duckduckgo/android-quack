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
// available; such a device is not ready. Its zero value is nonready. The creator
// owns Packages; SelectTarget copies collections retained in a selection error.
type Device struct {
	Serial   string
	State    DeviceState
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

// TargetErrorCode identifies why discovery did not select one target.
type TargetErrorCode string

const (
	// NoTarget reports no discovered app matching the request on a ready device.
	NoTarget TargetErrorCode = "no_target"
	// AmbiguousTarget reports multiple matching targets.
	AmbiguousTarget TargetErrorCode = "ambiguous_target"
	// UnavailableTarget reports matching devices that are not ready for Quack use.
	UnavailableTarget TargetErrorCode = "unavailable_target"
)

// TargetError contains the requested filters, matching ready targets, and the
// discovery snapshot. SerialSource identifies an adapter-supplied filter source
// when fallback selection is used. Its slices belong to the caller, independently
// of input.
type TargetError struct {
	Code         TargetErrorCode
	Serial       string
	Package      string
	SerialSource string
	Candidates   []Target
	Devices      []Device
}

// Error describes a selection failure without adapter-specific instructions.
func (e *TargetError) Error() string {
	return fmt.Sprintf("%s: device %q app %q", e.Code, e.Serial, e.Package)
}

// SelectTarget selects exactly one discovered app on a device whose state is
// DeviceReady. Empty serial and pkg omit their respective filters. Other values
// match exactly; they never invent an app absent from discovery. Failures return
// a TargetError and an empty target. UnavailableTarget requires a matching
// nonready device and no matching ready device, regardless of the package filter.
// This function reads no environmental state. Do not mutate devices or their
// package slices during selection.
func SelectTarget(devices []Device, serial string, pkg string) (Target, error) {
	problem := &TargetError{
		Serial:  serial,
		Package: pkg,
	}
	var unavailable, ready bool
	for _, device := range devices {
		copy := device
		copy.Packages = slices.Clone(device.Packages)
		problem.Devices = append(problem.Devices, copy)
		if serial != "" && serial != device.Serial {
			continue
		}
		if device.State != DeviceReady {
			unavailable = true
			continue
		}
		ready = true
		for _, candidate := range device.Packages {
			if pkg == "" || pkg == candidate {
				problem.Candidates = append(problem.Candidates, Target{
					Serial:  device.Serial,
					Package: candidate,
				})
			}
		}
	}
	switch len(problem.Candidates) {
	case 1:
		return problem.Candidates[0], nil
	case 0:
		problem.Code = NoTarget
		if unavailable && !ready {
			problem.Code = UnavailableTarget
		}
	default:
		problem.Code = AmbiguousTarget
	}
	return Target{}, problem
}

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
	source := "explicit device"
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
