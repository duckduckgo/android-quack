package android_test

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/android"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeviceShellSeparatesStreamsAndNonzeroRemoteStatus(t *testing.T) {
	client := android.Client{}
	serveADB(t, func(conn net.Conn) {
		assertADBRequest(t, conn, "host:transport:ready")
		_, _ = io.WriteString(conn, "OKAY")
		assertADBRequest(t, conn, `shell,v2,raw:printf "$TOKEN"`)
		_, _ = io.WriteString(conn, "OKAY")
		var closeInput [5]byte
		_, err := io.ReadFull(conn, closeInput[:])
		require.NoError(t, err)
		assert.Equal(t, [5]byte{
			4,
			0,
			0,
			0,
			0,
		}, closeInput)
		shellPacket(t, conn, 1, []byte{
			0xc3,
		})
		shellPacket(t, conn, 2, []byte("err\n"))
		shellPacket(t, conn, 1, []byte{
			0xa9,
			'\n',
		})
		shellPacket(t, conn, 3, []byte{
			7,
		})
	})

	result, err := client.Shell(context.Background(), domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	}, `printf "$TOKEN"`)

	require.NoError(t, err)
	assert.Equal(t, domain.CommandResult{
		ExitCode: 7,
		Stdout:   "é\n",
		Stderr:   "err\n",
	}, result)
}

func TestDeviceShellCancellationClosesConnection(t *testing.T) {
	client := android.Client{}
	entered := make(chan struct{})
	closed := make(chan error, 1)
	serveADB(t, func(conn net.Conn) {
		assertADBRequest(t, conn, "host:transport:ready")
		_, _ = io.WriteString(conn, "OKAY")
		assertADBRequest(t, conn, "shell,v2,raw:sleep 60")
		_, _ = io.WriteString(conn, "OKAY")
		var closeInput [5]byte
		_, err := io.ReadFull(conn, closeInput[:])
		require.NoError(t, err)
		close(entered)
		var data [1]byte
		_, err = conn.Read(data[:])
		closed <- err
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := client.Shell(ctx, domain.Target{
			Serial:  "ready",
			Package: "com.example.app",
		}, "sleep 60")
		done <- err
	}()

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("shell was not entered")
	}
	cancel()
	var err error
	select {
	case err = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("shell did not cancel")
	}

	assert.ErrorIs(t, err, context.Canceled)
	select {
	case err = <-closed:
		assert.ErrorIs(t, err, io.EOF)
	case <-time.After(5 * time.Second):
		t.Fatal("shell connection was not closed")
	}
}

func TestDeviceShellMissingExitFrameIsTransportFailure(t *testing.T) {
	client := android.Client{}
	serveADB(t, func(conn net.Conn) {
		assertADBRequest(t, conn, "host:transport:ready")
		_, _ = io.WriteString(conn, "OKAY")
		assertADBRequest(t, conn, "shell,v2,raw:exit 0")
		_, _ = io.WriteString(conn, "OKAY")
		var closeInput [5]byte
		_, _ = io.ReadFull(conn, closeInput[:])
	})

	result, err := client.Shell(context.Background(), domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	}, "exit 0")

	assert.ErrorIs(t, err, io.EOF)
	assert.Equal(t, domain.CommandResult{}, result)
}

func TestDeviceShellRejectsInvalidOutputInsteadOfRepairingIt(t *testing.T) {
	client := android.Client{}
	serveADB(t, func(conn net.Conn) {
		assertADBRequest(t, conn, "host:transport:ready")
		_, _ = io.WriteString(conn, "OKAY")
		assertADBRequest(t, conn, "shell,v2,raw:binary")
		_, _ = io.WriteString(conn, "OKAY")
		var closeInput [5]byte
		_, _ = io.ReadFull(conn, closeInput[:])
		shellPacket(t, conn, 1, []byte{
			0xff,
		})
		shellPacket(t, conn, 3, []byte{
			0,
		})
	})

	_, err := client.Shell(context.Background(), domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	}, "binary")

	var problem *android.Error
	require.ErrorAs(t, err, &problem)
	assert.EqualError(t, problem.Cause, "device command output must be UTF-8")
}
