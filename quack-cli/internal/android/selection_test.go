package android_test

import (
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/android"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
)

func TestDeviceFallbackTranslatesAndroidEnvironment(t *testing.T) {
	environment := map[string]string{
		"ANDROID_SERIAL": "phone",
	}

	fallback := android.DeviceFallback(environment)

	assert.Equal(t, domain.DeviceFilter{
		Serial: "phone",
		Source: "ANDROID_SERIAL",
	}, fallback)
}

func TestTargetVariablesExposeSelectedAndroidSerial(t *testing.T) {
	target := domain.Target{
		Serial:  "selected",
		Package: "com.example.app",
	}

	variables := android.TargetVariables(target)

	assert.Equal(t, map[string]string{
		"ANDROID_SERIAL": "selected",
	}, variables)
}
