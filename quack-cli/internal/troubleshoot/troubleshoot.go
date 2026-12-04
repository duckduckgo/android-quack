// Package troubleshoot explains target selection failures to people. It owns
// the headline and fix text that the CLI and TUI show for each
// domain.TargetErrorCode, so both surfaces say the same thing. Text is lower
// case without a trailing period; callers may capitalize it.
package troubleshoot

import (
	"fmt"
	"slices"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
)

// Headline names the problem in one line. Device problems name the blocked
// device, or count them when several share the problem.
func Headline(problem *domain.TargetError) string {
	blocked := problem.Blocked()
	on := func() string {
		if len(blocked) == 1 {
			return blocked[0].Serial
		}
		return fmt.Sprintf("%d devices", len(blocked))
	}
	are := func(state string) string {
		if len(blocked) == 1 {
			return blocked[0].Serial + " is " + state
		}
		return fmt.Sprintf("%d devices are %s", len(blocked), state)
	}
	switch problem.Code {
	case domain.AdbMissing:
		return "adb not found"
	case domain.AdbFailed:
		return "couldn't list devices"
	case domain.NoDevices:
		return "no devices found"
	case domain.UnauthorizedDevice:
		return are("unauthorized")
	case domain.OfflineDevice:
		return are("offline")
	case domain.FailedDeviceQuery:
		if slices.ContainsFunc(blocked, func(d domain.Device) bool { return d.Problem != "" }) {
			return "couldn't query " + on()
		}
		return are("not ready")
	case domain.NoApp:
		return "no app with Quack found on " + on()
	case domain.NoTarget:
		if len(blocked) == 0 {
			if problem.SerialSource == "" || problem.SerialSource == domain.ExplicitDeviceSource {
				return "no device matches --device " + problem.Serial
			}
			return fmt.Sprintf("no device matches %s=%s", problem.SerialSource, problem.Serial)
		}
		return fmt.Sprintf("no app matches --app %s on %s", problem.Package, on())
	case domain.AmbiguousTarget:
		return "multiple targets match"
	default:
		return problem.Error()
	}
}

// Advice tells how to fix a problem that is not tied to one device. It is empty
// when each blocked device carries its own fix; see DeviceFix.
func Advice(problem *domain.TargetError) string {
	switch problem.Code {
	case domain.AdbMissing:
		return "install Android SDK platform-tools and put adb on your PATH"
	case domain.AdbFailed:
		return "try adb kill-server"
	case domain.NoDevices:
		return "start an emulator or connect a phone with USB debugging on"
	case domain.NoTarget:
		return "check --device, --app and ANDROID_SERIAL against the devices below"
	case domain.AmbiguousTarget:
		return "select one with --device SERIAL and --app PACKAGE"
	default:
		return ""
	}
}

// DeviceFix tells how to make device offer an app matching pkg. A device that
// discovery could not query shows its Problem; one in an unmodeled state gets
// generic advice. It is empty when the device already offers a matching app or
// when only the filter excludes it.
func DeviceFix(device domain.Device, pkg string) string {
	switch device.Blocker(pkg) {
	case domain.UnauthorizedDevice:
		return "accept the USB debugging prompt on the device"
	case domain.OfflineDevice:
		return "reconnect it, or restart adb with adb kill-server"
	case domain.FailedDeviceQuery:
		if device.Problem != "" {
			return device.Problem
		}
		return "wait for it to boot into Android, or check its USB connection and permissions"
	case domain.NoApp:
		return "install a debug build that includes com.duckduckgo:android-quack"
	default:
		return ""
	}
}
