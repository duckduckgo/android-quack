package android_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLongActionKeepsAppAliveAndJoinsWatchdogOnCompletion(t *testing.T) {
	client := adbFixture(t)
	listener := watchdogListener(t)
	reply := make(chan struct{})
	closed := make(chan error, 1)
	serveApp(t, func(conn net.Conn) {
		_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
		fmt.Fprintln(conn, `{"hello":{"protocol":1,"app":{"package":"com.example.app"}}}`)
		_, _ = bufio.NewReader(conn).ReadString('\n')
		<-reply
		fmt.Fprintln(conn, `{"type":"result","status":"ok","message":"done"}`)
		_, err := conn.Read(make([]byte, 1))
		closed <- err
	})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	prepared := preparedAction(t, "app.greet", map[string]domain.Input{"name": domain.TextInput("Ada")})
	outcomes := make(chan domain.Outcome, 1)
	failures := make(chan *runner.ExecutionFailure, 1)

	go func() {
		outcome, failure := client.Execute(ctx, prepared, nil)
		outcomes <- outcome
		failures <- failure
	}()
	watchdog, err := listener.Accept()
	require.NoError(t, err)
	defer watchdog.Close()
	require.NoError(t, watchdog.SetDeadline(time.Now().Add(3*time.Second)))
	command, err := bufio.NewReader(watchdog).ReadString('\n')
	require.NoError(t, err)
	close(reply)
	outcome := <-outcomes
	failure := <-failures

	assert.Nil(t, failure)
	assert.Equal(t, domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered, Message: "done"}, outcome)
	assert.Equal(t, "-s ready shell am start-foreground-service -n com.example.app/com.duckduckgo.quack.android.QuackService\n", command)
	_, err = watchdog.Read(make([]byte, 1))
	assert.ErrorIs(t, err, io.EOF)
	assert.ErrorIs(t, <-closed, io.EOF)
}

func TestCancelLongActionStopsWatchdogAndClosesConnection(t *testing.T) {
	client := adbFixture(t)
	listener := watchdogListener(t)
	closed := make(chan error, 1)
	serveApp(t, func(conn net.Conn) {
		_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
		fmt.Fprintln(conn, `{"hello":{"protocol":1,"app":{"package":"com.example.app"}}}`)
		_, _ = bufio.NewReader(conn).ReadString('\n')
		_, err := conn.Read(make([]byte, 1))
		closed <- err
	})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	prepared := preparedAction(t, "app.greet", map[string]domain.Input{"name": domain.TextInput("Ada")})
	failures := make(chan *runner.ExecutionFailure, 1)
	go func() {
		_, failure := client.Execute(ctx, prepared, nil)
		failures <- failure
	}()
	watchdog, err := listener.Accept()
	require.NoError(t, err)
	defer watchdog.Close()
	require.NoError(t, watchdog.SetDeadline(time.Now().Add(3*time.Second)))
	_, err = bufio.NewReader(watchdog).ReadString('\n')
	require.NoError(t, err)

	cancel()
	failure := <-failures

	require.NotNil(t, failure)
	assert.ErrorIs(t, failure.Cause, context.Canceled)
	assert.Equal(t, domain.RequestUnanswered, failure.Request)
	_, err = watchdog.Read(make([]byte, 1))
	assert.ErrorIs(t, err, io.EOF)
	assert.ErrorIs(t, <-closed, io.EOF)
}

func TestShortActionDoesNotStartForegroundService(t *testing.T) {
	client := adbFixture(t)
	listener := watchdogListener(t)
	serveApp(t, func(conn net.Conn) {
		fmt.Fprintln(conn, `{"hello":{"protocol":1,"app":{"package":"com.example.app"}}}`)
		_, _ = bufio.NewReader(conn).ReadString('\n')
		fmt.Fprintln(conn, `{"type":"result","status":"ok","message":"done"}`)
	})
	prepared := preparedAction(t, "app.greet", map[string]domain.Input{"name": domain.TextInput("Ada")})

	outcome, failure := client.Execute(context.Background(), prepared, nil)
	require.NoError(t, listener.(*net.TCPListener).SetDeadline(time.Now().Add(3200*time.Millisecond)))
	watchdog, err := listener.Accept()
	if watchdog != nil {
		watchdog.Close()
	}

	assert.Nil(t, failure)
	assert.Equal(t, domain.RunOK, outcome.Status)
	var timeout net.Error
	require.ErrorAs(t, err, &timeout)
	assert.True(t, timeout.Timeout())
}
