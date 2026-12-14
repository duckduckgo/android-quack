package protocol_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/protocol"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunRequestPreservesResolvedArgumentsAndAbsence(t *testing.T) {
	prepared := preparedAction(t, "app.params", map[string]domain.Input{
		"size":  domain.TextInput("-9223372036854775808"),
		"tag":   domain.TextInput("[]"),
		"ratio": domain.TextInput("-0"),
	})

	request, err := protocol.RunRequest(prepared)

	require.NoError(t, err)
	assert.Equal(
		t,
		"{\"method\":\"run_capability\",\"id\":\"app.params\",\"args\":{\"empty\":\"\",\"empty_tags\":[],\"flag\":\"false\",\"ratio\":\"-0\",\"size\":\"-9223372036854775808\",\"tag\":[],\"theme\":\"dark\",\"zero\":\"0\"}}\n",
		string(request),
	)
}

func TestRunRequestAcceptsEncodedByteLimitBeforeNewline(t *testing.T) {
	prefix := `{"method":"run_capability","id":"app.greet","args":{"name":"\u003c`
	suffix := `","times":"1"}}`
	text := "<" + strings.Repeat("a", 65536-len(prefix)-len(suffix))
	prepared := preparedAction(t, "app.greet", map[string]domain.Input{
		"name": domain.LiteralInput(text),
	})

	request, err := protocol.RunRequest(prepared)

	require.NoError(t, err)
	assert.Equal(t, prefix+text[1:]+suffix+"\n", string(request))
}

func TestRunRequestRejectsAboveEncodedByteLimit(t *testing.T) {
	prefix := `{"method":"run_capability","id":"app.greet","args":{"name":"\u003c`
	suffix := `","times":"1"}}`
	text := "<" + strings.Repeat("a", 65537-len(prefix)-len(suffix))
	prepared := preparedAction(t, "app.greet", map[string]domain.Input{
		"name": domain.LiteralInput(text),
	})

	request, err := protocol.RunRequest(prepared)

	assert.EqualError(t, err, "request exceeds 65536 bytes")
	assert.Nil(t, request)
}

func TestReadReplyPreservesOrderedLogsExactDataAndFirstTerminal(t *testing.T) {
	text := fixtureLine(t, "frames/notification") + "\n" + fixtureLine(t, "frames/notification-with-null-data") + "\n" +
		"{\"type\":\"log\",\"message\":\"exact\",\"data\":1.000000000000000001e-20}\n" +
		"{\"type\":\"result\",\"status\":\"ok\",\"message\":\"done\",\"data\":{\"number\":18446744073709551617}}\n" +
		"{\"type\":\"log\",\"message\":\"too late\"}\n"
	reader := bufio.NewReader(strings.NewReader(text))
	var logs []domain.Log

	outcome, err := protocol.ReadReply(context.Background(), reader, func(log domain.Log) error {
		logs = append(logs, log)
		return nil
	})

	require.NoError(t, err)
	assert.Equal(t, []domain.Log{
		{
			Message: "Started",
		},
		{
			Message: "Started",
			Data:    json.RawMessage("null"),
		},
		{
			Message: "exact",
			Data:    json.RawMessage("1.000000000000000001e-20"),
		},
	}, logs)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunOK,
		Request: domain.RequestAnswered,
		Message: "done",
		Data:    json.RawMessage(`{"number":18446744073709551617}`),
	}, outcome)
	remaining, err := reader.ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "{\"type\":\"log\",\"message\":\"too late\"}\n", remaining)
}

func TestReadReplyRetainsAppErrorAndNullData(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader(fixtureLine(t, "frames/error-with-null-data") + "\n"))

	outcome, err := protocol.ReadReply(context.Background(), reader, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunError,
		Request: domain.RequestAnswered,
		Code:    "rejected",
		Message: "User not found",
		Data:    json.RawMessage("null"),
	}, outcome)
}

func TestReadReplyRejectsMalformedFields(t *testing.T) {
	cases := []struct {
		name       string
		frame      string
		diagnostic string
	}{
		{
			"missing type",
			`{}`,
			"action frame.type",
		},
		{
			"null type",
			`{"type":null}`,
			"action frame.type",
		},
		{
			"missing message",
			`{"type":"log"}`,
			"action frame.message",
		},
		{
			"null message",
			`{"type":"log","message":null}`,
			"action frame.message",
		},
		{
			"unknown frame",
			`{"type":"hello","message":""}`,
			"action frame.type",
		},
		{
			"missing status",
			`{"type":"result","message":""}`,
			"result.status",
		},
		{
			"local status",
			`{"type":"result","message":"","status":"canceled"}`,
			"result.status",
		},
		{
			"missing code",
			`{"type":"result","status":"error","message":"failed"}`,
			"result.code",
		},
		{
			"empty code",
			`{"type":"result","status":"error","message":"failed","code":""}`,
			"result.code",
		},
		{
			"null code",
			`{"type":"result","status":"error","message":"failed","code":null}`,
			"result.code",
		},
		{
			"numeric code",
			`{"type":"result","status":"error","message":"failed","code":1}`,
			"result.code",
		},
		{
			"success code number",
			`{"type":"result","status":"ok","message":"done","code":1}`,
			"result.code",
		},
		{
			"success code null",
			`{"type":"result","status":"ok","message":"done","code":null}`,
			"result.code",
		},
		{
			"success code string",
			`{"type":"result","status":"ok","message":"done","code":"rejected"}`,
			"result.code",
		},
		{
			"malformed JSON",
			`broken`,
			"action frame",
		},
		{
			"unpaired surrogate",
			`{"type":"log","message":"\ud800"}`,
			"surrogate",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := bufio.NewReader(strings.NewReader(tc.frame + "\n"))

			outcome, err := protocol.ReadReply(context.Background(), reader, nil)

			require.ErrorContains(t, err, tc.diagnostic)
			assert.Equal(t, domain.Outcome{}, outcome)
		})
	}
}

func TestReadReplyCallbackFailureStopsBeforeNextFrame(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("{\"type\":\"log\",\"message\":\"first\"}\nsecond\n"))
	sinkError := errors.New("sink closed")
	var logs []domain.Log

	outcome, err := protocol.ReadReply(context.Background(), reader, func(log domain.Log) error {
		logs = append(logs, log)
		return sinkError
	})

	assert.ErrorIs(t, err, sinkError)
	assert.Equal(t, domain.Outcome{}, outcome)
	assert.Equal(t, []domain.Log{
		{
			Message: "first",
		},
	}, logs)
	remaining, err := reader.ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "second\n", remaining)
}

func TestReadReplyChecksCancellationBeforeBufferedFrame(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("{\"type\":\"log\",\"message\":\"first\"}\nsecond\n"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var logs []domain.Log

	outcome, err := protocol.ReadReply(ctx, reader, func(log domain.Log) error {
		logs = append(logs, log)
		cancel()
		return nil
	})

	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, domain.Outcome{}, outcome)
	assert.Equal(t, []domain.Log{
		{
			Message: "first",
		},
	}, logs)
	remaining, err := reader.ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "second\n", remaining)
}

func TestReadReplyPreservesDataTokensAndPresence(t *testing.T) {
	cases := []struct {
		name  string
		field string
		data  json.RawMessage
	}{
		{
			"absent",
			"",
			nil,
		},
		{
			"null",
			`,"data":null`,
			json.RawMessage(`null`),
		},
		{
			"negative zero",
			`,"data":-0`,
			json.RawMessage(`-0`),
		},
		{
			"exponent",
			`,"data":1.2300E+1000`,
			json.RawMessage(`1.2300E+1000`),
		},
		{
			"integer",
			`,"data":-9223372036854775809`,
			json.RawMessage(`-9223372036854775809`),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text := `{"type":"log","message":"value"` + tc.field + "}\n" +
				`{"type":"result","status":"ok","message":"done"` + tc.field + "}\n"
			reader := bufio.NewReader(strings.NewReader(text))
			var logs []domain.Log

			outcome, err := protocol.ReadReply(context.Background(), reader, func(log domain.Log) error {
				logs = append(logs, log)
				return nil
			})

			require.NoError(t, err)
			assert.Equal(t, []domain.Log{
				{
					Message: "value",
					Data:    tc.data,
				},
			}, logs)
			assert.Equal(t, domain.Outcome{
				Status:  domain.RunOK,
				Request: domain.RequestAnswered,
				Message: "done",
				Data:    tc.data,
			}, outcome)
		})
	}
}

func TestReadReplyDiscardsLogsWithoutCallback(t *testing.T) {
	reader := bufio.NewReader(
		strings.NewReader("{\"type\":\"log\",\"message\":\"ignored\"}\n{\"type\":\"result\",\"status\":\"ok\",\"message\":\"done\"}\n"),
	)

	outcome, err := protocol.ReadReply(context.Background(), reader, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunOK,
		Request: domain.RequestAnswered,
		Message: "done",
	}, outcome)
}
