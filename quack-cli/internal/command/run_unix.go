//go:build darwin || linux

// Package command runs synchronous host commands with owned process groups.
package command

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
)

const outputLimit = 1024 * 1024
const terminateGrace = 250 * time.Millisecond
const drainDeadline = 500 * time.Millisecond

// Run invokes /bin/sh -c with literal command text and the supplied directory and
// complete environment. Quack does not expand text; the invoked shell interprets
// it. Text must be valid UTF-8 without NUL and cwd must be absolute.
// Nonzero exits return their status and untrimmed UTF-8 streams. A signal exit is
// 128 plus its Unix signal number. Each stream is limited to 1 MiB. Invalid output
// UTF-8 and overflow fail. Any error returns a zero result, discarding output.
//
// The command owns a Unix process group, direct child, and output readers. On
// cancellation it sends TERM, then KILL after 250 ms. After the direct child exits,
// output has 500 ms to close. Cleanup closes retained pipes and joins readers;
// background group members are terminated before return. Processes that leave
// the group are outside this guarantee. Accepted completion survives later
// cancellation. An empty environment supplies no host variables. Callers must
// not mutate environment during Run.
func Run(ctx context.Context, text string, cwd string, environment map[string]string) (domain.CommandResult, error) {
	if err := ctx.Err(); err != nil {
		return domain.CommandResult{}, err
	}
	if !ValidText(text) || !filepath.IsAbs(cwd) {
		return domain.CommandResult{}, errors.New("host command requires valid text and an absolute working directory")
	}
	cmd := exec.Command("/bin/sh", "-c", text)
	cmd.Dir = cwd
	cmd.Env = []string{}
	for name, value := range environment {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
	stdout, outWriter, err := os.Pipe()
	if err != nil {
		return domain.CommandResult{}, err
	}
	defer stdout.Close()
	defer outWriter.Close()
	stderr, errWriter, err := os.Pipe()
	if err != nil {
		return domain.CommandResult{}, err
	}
	defer stderr.Close()
	defer errWriter.Close()
	cmd.Stdout = outWriter
	cmd.Stderr = errWriter
	if err = cmd.Start(); err != nil {
		return domain.CommandResult{}, err
	}
	outWriter.Close()
	errWriter.Close()
	type stream struct {
		output bool
		text   string
		err    error
	}
	streams := make(chan stream, 2)
	read := func(file *os.File, output bool) {
		var buffer bytes.Buffer
		_, err := io.Copy(&buffer, io.LimitReader(file, outputLimit+1))
		if buffer.Len() > outputLimit {
			err = errors.New("command output exceeds 1 MiB per stream")
		}
		if !utf8.Valid(buffer.Bytes()) {
			err = errors.New("command output must be UTF-8")
		}
		streams <- stream{
			output: output,
			text:   buffer.String(),
			err:    err,
		}
	}
	go read(stdout, true)
	go read(stderr, false)
	exited := make(chan error, 1)
	go func() {
		exited <- cmd.Wait()
	}()
	var result domain.CommandResult
	var waitErr, runErr error
	waited := false
	received := 0
	stopped := false
	var drain <-chan time.Time
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		terminateGroup(cmd.Process.Pid)
		if timer != nil {
			timer.Stop()
		}
		timer = time.NewTimer(drainDeadline)
		drain = timer.C
	}
	canceled := ctx.Done()
	for !waited || received < 2 {
		select {
		case <-canceled:
			runErr = ctx.Err()
			canceled = nil
			stop()
		case waitErr = <-exited:
			waited = true
			exited = nil
			if !stopped {
				timer = time.NewTimer(drainDeadline)
				drain = timer.C
			}
		case value := <-streams:
			received++
			if value.output {
				result.Stdout = value.text
			} else {
				result.Stderr = value.text
			}
			if value.err != nil && runErr == nil {
				runErr = value.err
				stop()
			}
		case <-drain:
			drain = nil
			if !stopped {
				runErr = errors.New("command output did not close within 500 ms of child exit")
				stop()
			} else {
				stdout.Close()
				stderr.Close()
			}
		}
	}
	if !stopped {
		terminateGroup(cmd.Process.Pid)
	}
	if runErr != nil {
		return domain.CommandResult{}, runErr
	}
	var exit *exec.ExitError
	if waitErr != nil && !errors.As(waitErr, &exit) {
		return domain.CommandResult{}, waitErr
	}
	result.ExitCode = int64(cmd.ProcessState.ExitCode())
	if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		result.ExitCode = 128 + int64(status.Signal())
	}
	return result, nil
}

func terminateGroup(pid int) {
	if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil {
		return
	}
	timer := time.NewTimer(terminateGrace)
	<-timer.C
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}

// ValidText reports whether text is valid UTF-8 without NUL. Empty text is valid;
// shell syntax is not validated.
func ValidText(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsRune(text, 0)
}
