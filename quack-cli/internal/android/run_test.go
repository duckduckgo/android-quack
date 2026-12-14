package android_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/android"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExecuteRejectsRequestAboveEncodedByteLimitBeforeIO(t *testing.T) {
	adbFixture(t)
	prefix := `{"method":"run_capability","id":"app.greet","args":{"name":"\u003c`
	suffix := `","times":"1"}}`
	text := "<" + strings.Repeat("a", 65537-len(prefix)-len(suffix))
	prepared := preparedAction(t, "app.greet", map[string]domain.Input{
		"name": domain.LiteralInput(text),
	})
	client := android.Client{
		ADB: "unavailable-adb",
	}

	outcome, failure := client.Execute(context.Background(), prepared, nil)

	var problem *android.Error
	require.NotNil(t, failure)
	assert.Equal(t, domain.Outcome{}, outcome)
	require.ErrorAs(t, failure.Cause, &problem)
	assert.Equal(t, "encode action", problem.Op)
	assert.Equal(t, prepared.Target(), problem.Target)
	assert.EqualError(t, problem.Cause, "request exceeds 65536 bytes")
	assert.False(t, failure.Disconnected)
	assert.Equal(t, domain.RequestNotSent, failure.Request)
}

func TestRunDeliversRequestLogsAndOutcomeAndClosesConnection(t *testing.T) {
	client := adbFixture(t)
	prepared := preparedRun(t, "app.greet", map[string]domain.Input{
		"name": domain.TextInput("Ada"),
	})
	line := make(chan string, 1)
	closed := make(chan error, 1)
	serveApp(t, func(conn net.Conn) {
		fmt.Fprintln(conn, `{"hello":{"protocol":1,"app":{"package":"com.example.app"}}}`)
		request, _ := bufio.NewReader(conn).ReadString('\n')
		line <- request
		fmt.Fprint(conn, "{\"type\":\"log\",\"message\":\"started\"}\n{\"type\":\"result\",\"status\":\"ok\",\"message\":\"done\"}\n")
		_, err := conn.Read(make([]byte, 1))
		closed <- err
	})
	var logs []domain.Log
	app := runner.Runner{
		Executor: client,
	}

	outcome, err := app.Run(context.Background(), prepared, func(event domain.Event) error {
		log := event.(domain.Log)
		logs = append(logs, log)
		return nil
	})

	require.NoError(t, err)
	assert.Equal(t, "{\"method\":\"run_capability\",\"id\":\"app.greet\",\"args\":{\"name\":\"Ada\",\"times\":\"1\"}}\n", <-line)
	assert.Equal(t, []domain.Log{
		{
			Message: "started",
		},
	}, logs)
	assert.Equal(t, domain.Outcome{
		Status:  domain.RunOK,
		Request: domain.RequestAnswered,
		Message: "done",
	}, outcome)
	assert.ErrorIs(t, <-closed, io.EOF)
}

func TestExecuteRejectsBrokenReplyAndClosesConnection(t *testing.T) {
	client := adbFixture(t)
	prepared := preparedAction(t, "app.params", nil)
	closed := make(chan error, 1)
	serveApp(t, func(conn net.Conn) {
		fmt.Fprintln(conn, `{"hello":{"protocol":1,"app":{"package":"com.example.app"}}}`)
		_, _ = bufio.NewReader(conn).ReadString('\n')
		fmt.Fprintln(conn, `{"type":"result","status":"error","message":"failed"}`)
		_, err := conn.Read(make([]byte, 1))
		closed <- err
	})

	outcome, failure := client.Execute(context.Background(), prepared, nil)

	var problem *android.Error
	require.NotNil(t, failure)
	assert.Equal(t, domain.Outcome{}, outcome)
	require.ErrorAs(t, failure.Cause, &problem)
	assert.Equal(t, "read action reply", problem.Op)
	assert.EqualError(t, problem.Cause, "result.code: missing required field")
	assert.False(t, failure.Disconnected)
	assert.Equal(t, domain.RequestUnanswered, failure.Request)
	assert.ErrorIs(t, <-closed, io.EOF)
}

func TestRunCancellationAfterDispatchClosesConnection(t *testing.T) {
	client := adbFixture(t)
	prepared := preparedRun(t, "app.params", nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	closed := make(chan error, 1)
	serveApp(t, func(conn net.Conn) {
		fmt.Fprintln(conn, `{"hello":{"protocol":1,"app":{"package":"com.example.app"}}}`)
		_, _ = bufio.NewReader(conn).ReadString('\n')
		cancel()
		_, err := conn.Read(make([]byte, 1))
		closed <- err
	})
	app := runner.Runner{
		Executor: client,
	}

	outcome, err := app.Run(ctx, prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.RunCanceled, outcome.Status)
	assert.Equal(t, domain.RequestUnanswered, outcome.Request)
	assert.ErrorIs(t, outcome.Cause, context.Canceled)
	assert.ErrorIs(t, <-closed, io.EOF)
}

func TestExecuteReportsDisconnectsAndMalformedFrames(t *testing.T) {
	cases := []struct {
		name         string
		reply        string
		disconnected bool
		cause        error
	}{
		{
			name:         "EOF",
			disconnected: true,
			cause:        io.EOF,
		},
		{
			name:         "partial frame EOF",
			reply:        `{ "type":`,
			disconnected: true,
			cause:        io.EOF,
		},
		{
			name:         "malformed JSON",
			reply:        "broken\n",
			disconnected: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := adbFixture(t)
			prepared := preparedAction(t, "app.params", nil)
			serveApp(t, func(conn net.Conn) {
				fmt.Fprintln(conn, `{"hello":{"protocol":1,"app":{"package":"com.example.app"}}}`)
				_, _ = bufio.NewReader(conn).ReadString('\n')
				fmt.Fprint(conn, tc.reply)
			})

			outcome, failure := client.Execute(context.Background(), prepared, nil)

			require.NotNil(t, failure)
			assert.Equal(t, domain.Outcome{}, outcome)
			assert.Equal(t, tc.disconnected, failure.Disconnected)
			assert.Equal(t, domain.RequestUnanswered, failure.Request)
			require.Error(t, failure.Cause)
			if tc.cause != nil {
				assert.ErrorIs(t, failure.Cause, tc.cause)
			}
		})
	}
}

func TestExecuteHelloFailureDoesNotDispatch(t *testing.T) {
	cases := []struct {
		name         string
		hello        string
		disconnected bool
	}{
		{
			"closed",
			"",
			true,
		},
		{
			"malformed",
			"{}\n",
			false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := adbFixture(t)
			prepared := preparedAction(t, "app.params", nil)
			serveApp(t, func(conn net.Conn) {
				fmt.Fprint(conn, tc.hello)
			})

			outcome, failure := client.Execute(context.Background(), prepared, nil)

			require.NotNil(t, failure)
			assert.Equal(t, domain.Outcome{}, outcome)
			assert.Equal(t, tc.disconnected, failure.Disconnected)
			assert.Equal(t, domain.RequestNotSent, failure.Request)
			require.Error(t, failure.Cause)
		})
	}
}

func TestExecuteResetDisconnectsWithUnknownCompletion(t *testing.T) {
	client := adbFixture(t)
	prepared := preparedAction(t, "app.params", nil)
	serveApp(t, func(conn net.Conn) {
		fmt.Fprintln(conn, `{"hello":{"protocol":1,"app":{"package":"com.example.app"}}}`)
		_, _ = bufio.NewReader(conn).ReadString('\n')
		_ = conn.(*net.TCPConn).SetLinger(0)
	})

	outcome, failure := client.Execute(context.Background(), prepared, nil)

	require.NotNil(t, failure)
	assert.Equal(t, domain.Outcome{}, outcome)
	assert.True(t, failure.Disconnected)
	assert.Equal(t, domain.RequestUnanswered, failure.Request)
	assert.ErrorIs(t, failure.Cause, syscall.ECONNRESET)
}

func TestExecuteCallbackErrorStopsReadingAndClosesConnection(t *testing.T) {
	client := adbFixture(t)
	prepared := preparedAction(t, "app.params", nil)
	sinkError := errors.New("log sink closed")
	closed := make(chan error, 1)
	serveApp(t, func(conn net.Conn) {
		fmt.Fprintln(conn, `{"hello":{"protocol":1,"app":{"package":"com.example.app"}}}`)
		_, _ = bufio.NewReader(conn).ReadString('\n')
		fmt.Fprint(conn, "{\"type\":\"log\",\"message\":\"first\"}\n{\"type\":\"log\",\"message\":\"second\"}\n")
		_, err := conn.Read(make([]byte, 1))
		closed <- err
	})
	var logs []domain.Log

	outcome, failure := client.Execute(context.Background(), prepared, func(log domain.Log) error {
		logs = append(logs, log)
		return sinkError
	})

	require.NotNil(t, failure)
	assert.Equal(t, domain.Outcome{}, outcome)
	assert.Equal(t, []domain.Log{
		{
			Message: "first",
		},
	}, logs)
	assert.Equal(t, domain.RequestUnanswered, failure.Request)
	assert.ErrorIs(t, failure.Cause, sinkError)
	assert.ErrorIs(t, <-closed, io.EOF)
}

func TestExecuteRejectsPreparedRecipeBeforeIO(t *testing.T) {
	id, err := domain.NewCapabilityID(domain.RecipeKind, "setup")
	require.NoError(t, err)
	recipe, err := domain.NewCapability(domain.CapabilitySpec{
		ID:     id,
		Source: "recipes.ts",
	})
	require.NoError(t, err)
	invocation, err := domain.NewPreparedInvocation(domain.Target{
		Serial:  "phone",
		Package: "app",
	}, recipe, nil, domain.ArgumentContext{})
	require.NoError(t, err)
	client := android.Client{
		ADB: "unavailable-adb",
	}

	outcome, failure := client.Execute(context.Background(), invocation, nil)

	assert.Equal(t, domain.Outcome{}, outcome)
	require.NotNil(t, failure)
	assert.Equal(t, domain.RequestNotSent, failure.Request)
	var problem *android.Error
	require.ErrorAs(t, failure.Cause, &problem)
	assert.Equal(t, "encode action", problem.Op)
	assert.EqualError(t, problem.Cause, "invocation must be a prepared action")
}
