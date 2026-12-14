package steptext

import (
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
)

func TestOutcomeLine(t *testing.T) {
	escaped := domain.StepFinished{Step: 2, Status: domain.StepFailed, Code: "open_app_failed", Message: "cannot open"}
	tests := []struct {
		name    string
		outcome domain.Outcome
		failed  domain.StepFinished
		line    string
	}{
		{
			name:    "success with message",
			outcome: domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered, Message: "Downloaded privacy config version 1797151125340"},
			line:    "Downloaded privacy config version 1797151125340",
		},
		{
			name:    "success without message",
			outcome: domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered},
			line:    "done",
		},
		{
			name:    "app rejects",
			outcome: domain.Outcome{Status: domain.RunError, Request: domain.RequestAnswered, Code: "denied", Message: "no account"},
			line:    "error: no account · denied",
		},
		{
			name:    "escaped step failure",
			outcome: domain.Outcome{Status: domain.RunError, Request: domain.RequestAnswered, Code: "open_app_failed", Message: "cannot open", Step: 2},
			failed:  escaped,
			line:    "failed",
		},
		{
			name:    "escaped step failure after an unanswered request",
			outcome: domain.Outcome{Status: domain.RunError, Request: domain.RequestUnanswered, Code: "open_app_failed", Message: "cannot open", Step: 2},
			failed:  escaped,
			line:    "failed · the app may have run the action",
		},
		{
			name:    "rethrown with a new message",
			outcome: domain.Outcome{Status: domain.RunError, Request: domain.RequestNotSent, Code: "open_app_failed", Message: "run setup first", Step: 2},
			failed:  escaped,
			line:    "error: run setup first · open_app_failed",
		},
		{
			name:    "failure named by another step",
			outcome: domain.Outcome{Status: domain.RunError, Request: domain.RequestNotSent, Code: "open_app_failed", Message: "cannot open", Step: 3},
			failed:  escaped,
			line:    "error: cannot open · open_app_failed",
		},
		{
			name:    "timeout after sending",
			outcome: domain.Outcome{Status: domain.RunCanceled, Request: domain.RequestUnanswered, Message: "context deadline exceeded"},
			line:    "canceled: context deadline exceeded · the app may have run the action",
		},
		{
			name:    "ctrl+c before sending",
			outcome: domain.Outcome{Status: domain.RunCanceled, Request: domain.RequestNotSent, Message: "context canceled"},
			line:    "canceled: context canceled",
		},
		{
			name:    "disconnect mid-action",
			outcome: domain.Outcome{Status: domain.RunDisconnected, Request: domain.RequestUnanswered, Message: "connection reset by peer"},
			line:    "disconnected: connection reset by peer · the app may have run the action",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.line, OutcomeLine(test.outcome, StepExplains(test.failed, test.outcome)))
		})
	}
}
