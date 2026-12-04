package domain_test

import (
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
)

func TestEnumCasingMatchesSharedAndroidContract(t *testing.T) {
	cases := enumCasingCases(t)
	for _, tc := range cases {
		t.Run(tc.Choice+"/"+tc.Input, func(t *testing.T) {
			p := parameter(t, domain.ParameterSpec{Name: "mode", Kind: domain.EnumKind, Choices: []string{tc.Choice}})
			value := stringValue(t, tc.Input)

			err := p.Validate(value)

			if tc.Matches {
				assert.NoError(t, err)
			} else {
				assertValidationError(t, err, domain.InvalidValueCategory, "mode", "value")
			}
		})
	}
}

func TestEnumAcceptsAdvertisedAndroidWireChoice(t *testing.T) {
	cases := enumCasingCases(t)
	for _, tc := range cases {
		t.Run(tc.Choice+"/"+tc.Input, func(t *testing.T) {
			p := parameter(t, domain.ParameterSpec{Name: "mode", Kind: domain.EnumKind, Choices: []string{tc.Choice}})
			value := stringValue(t, tc.WireChoice)

			err := p.Validate(value)

			assert.NoError(t, err)
		})
	}
}
