//go:build darwin || linux

package command_test

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/command"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommandPreservesNonzeroStatusAndStreams(t *testing.T) {
	cwd := commandDirectory(t)

	result, err := command.Run(context.Background(), `printf 'out\n'; printf 'err\n' >&2; exit 7`, cwd, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.CommandResult{
		ExitCode: 7,
		Stdout:   "out\n",
		Stderr:   "err\n",
	}, result)
}

func TestCommandUsesExplicitDirectoryAndLiteralEnvironment(t *testing.T) {
	cwd := commandDirectory(t)
	environment := map[string]string{
		"TOKEN": "${literal}",
		"EMPTY": "",
	}

	result, err := command.Run(context.Background(), `printf '%s\n' "$PWD" "$TOKEN" "$EMPTY"`, cwd, environment)

	require.NoError(t, err)
	assert.Equal(t, domain.CommandResult{
		Stdout: cwd + "\n${literal}\n\n",
	}, result)
}

func TestCancellationKillsTermIgnoringDescendantAfterParentExit(t *testing.T) {
	cwd := commandDirectory(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	text := `printf '%s' "$$" > "$PARENT"; /bin/sh -c 'trap "" TERM; printf "%s" "$$" > "$READY"; while :; do /bin/sleep 60; done' & exit 0`
	environment := map[string]string{
		"PARENT": filepath.Join(cwd, "parent"),
		"READY":  filepath.Join(cwd, "ready"),
	}
	go func() {
		_, err := command.Run(ctx, text, cwd, environment)
		done <- err
	}()
	child := awaitPID(t, environment["READY"])
	parent := awaitPID(t, environment["PARENT"])
	require.Eventually(t, func() bool {
		return syscall.Kill(parent, 0) == syscall.ESRCH
	}, 2*time.Second, time.Millisecond)

	cancel()
	var err error
	select {
	case err = <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("command cleanup did not return")
	}

	assert.ErrorIs(t, err, context.Canceled)
	assert.NotEqual(t, os.Getpid(), child)
	assert.Eventually(t, func() bool {
		return processStopped(child)
	}, 2*time.Second, time.Millisecond)
}

func TestRetainedOutputPipesHaveBoundedCleanup(t *testing.T) {
	cwd := commandDirectory(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	text := `/bin/sh -c 'trap "" TERM; printf "%s" "$$" > "$READY"; while :; do /bin/sleep 60; done' & exit 0`
	environment := map[string]string{
		"READY": filepath.Join(cwd, "ready"),
	}

	_, err := command.Run(ctx, text, cwd, environment)

	assert.NoError(t, ctx.Err())
	require.EqualError(t, err, "command output did not close within 500 ms of child exit")
	child := awaitPID(t, environment["READY"])
	assert.Eventually(t, func() bool {
		return processStopped(child)
	}, 2*time.Second, time.Millisecond)
}

func TestCommandOutputOverflowStopsProcess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := command.Run(ctx, `while :; do printf 'large output\n'; done`, t.TempDir(), nil)

	assert.NoError(t, ctx.Err())
	assert.EqualError(t, err, "command output exceeds 1 MiB per stream")
}

func TestInvalidCommandOutputIsNotRepaired(t *testing.T) {
	_, err := command.Run(context.Background(), `printf '\377'`, t.TempDir(), nil)

	assert.EqualError(t, err, "command output must be UTF-8")
}

func TestCommandSignalExitUsesShellStatus(t *testing.T) {
	cwd := commandDirectory(t)

	result, err := command.Run(context.Background(), `kill -TERM $$`, cwd, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.CommandResult{
		ExitCode: 143,
	}, result)
}
