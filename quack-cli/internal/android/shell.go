package android

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
)

// Shell runs literal command text over ADB shell v2 in raw mode with closed stdin.
// It preserves separate, untrimmed UTF-8 stdout/stderr and the remote exit status.
// Each stream is limited to 1 MiB. A nonzero remote status is not a transport
// failure. Invalid target syntax, invalid UTF-8, NUL, or a service request above
// 65535 bytes fails before connecting. The shell interprets text without host
// expansion. Any failure returns a zero result, discarding collected output.
// Cancellation closes and releases the connection and joins its watcher;
// it requests remote termination without confirming remote descendant cleanup.
func (c Client) Shell(ctx context.Context, target domain.Target, text string) (domain.CommandResult, error) {
	fail := func(err error) (domain.CommandResult, error) {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return domain.CommandResult{}, &Error{
			Op:     "shell",
			Target: target,
			Cause:  err,
		}
	}
	if !validSerial(target.Serial) || !packageName.MatchString(target.Package) || !utf8.ValidString(text) ||
		strings.ContainsRune(text, 0) ||
		len("shell,v2,raw:"+text) > 65535 {
		return fail(errors.New("invalid target or device command"))
	}
	address, err := adbServerAddress()
	if err != nil {
		return fail(err)
	}
	conn, err := connectService(ctx, address, target.Serial, "shell,v2,raw:"+text, "connect device shell")
	if err != nil {
		return fail(err)
	}
	defer conn.Close()
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		conn.Close()
	})
	defer func() {
		if !stop() {
			<-done
		}
	}()
	// Shell v2 requires an explicit close-stdin packet, even with no input.
	if _, err = conn.Write([]byte{
		4,
		0,
		0,
		0,
		0,
	}); err != nil {
		return fail(err)
	}
	var result domain.CommandResult
	for {
		var header [5]byte
		if _, err = io.ReadFull(conn, header[:]); err != nil {
			return fail(err)
		}
		length := binary.LittleEndian.Uint32(header[1:])
		if length > 1024*1024 {
			return fail(errors.New("device command output frame exceeds 1 MiB"))
		}
		data := make([]byte, int(length))
		if _, err = io.ReadFull(conn, data); err != nil {
			return fail(err)
		}
		switch header[0] {
		case 1:
			result.Stdout += string(data)
		case 2:
			result.Stderr += string(data)
		case 3:
			if len(data) != 1 {
				return fail(errors.New("invalid device command exit frame"))
			}
			if !utf8.ValidString(result.Stdout) || !utf8.ValidString(result.Stderr) {
				return fail(errors.New("device command output must be UTF-8"))
			}
			result.ExitCode = int64(data[0])
			return result, nil
		default:
			return fail(errors.New("unsupported device command frame"))
		}
		if len(result.Stdout) > 1024*1024 || len(result.Stderr) > 1024*1024 {
			return fail(errors.New("device command output exceeds 1 MiB per stream"))
		}
	}
}
