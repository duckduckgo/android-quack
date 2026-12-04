package android_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"os"
	"testing"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/protocol"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/require"
)

func fixtureLine(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile("../../../test-data/protocol/" + path + ".json")
	require.NoError(t, err)
	var line bytes.Buffer
	require.NoError(t, json.Compact(&line, data))
	return line.String()
}

func preparedAction(t *testing.T, name string, inputs map[string]domain.Input) domain.PreparedInvocation {
	t.Helper()
	catalog, err := protocol.DecodeCatalog([]byte(fixtureLine(t, "frames/actions-result")), "com.example.app")
	require.NoError(t, err)
	action, err := catalog.Lookup(name, domain.ActionKind)
	require.NoError(t, err)
	invocation, err := domain.NewPreparedInvocation(domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	}, action, inputs, domain.ArgumentContext{})
	require.NoError(t, err)
	return invocation
}

// preparedRun binds the adapter fixture to the runner's preparation snapshot.
func preparedRun(t *testing.T, name string, inputs map[string]domain.Input) runner.PreparedInvocation {
	t.Helper()
	invocation := preparedAction(t, name, inputs)
	catalog, err := domain.NewCatalog([]domain.Capability{
		invocation.Capability(),
	})
	require.NoError(t, err)
	app := runner.Runner{
		Catalog: runCatalog{
			target:  invocation.Target(),
			catalog: catalog,
		},
	}
	prepared, err := app.Prepare(context.Background(), domain.Invocation{
		Name:   invocation.Capability().ID().Name(),
		Inputs: inputs,
	}, nil)
	require.NoError(t, err)
	return prepared
}

type runCatalog struct {
	target  domain.Target
	catalog domain.Catalog
}

func (c runCatalog) Discover(ctx context.Context) ([]domain.Device, error) {
	return []domain.Device{
		{
			Serial: c.target.Serial,
			State:  domain.DeviceReady,
			Packages: []string{
				c.target.Package,
			},
		},
	}, nil
}
func (c runCatalog) Describe(ctx context.Context, target domain.Target) (runner.Description, error) {
	return runner.Description{Catalog: c.catalog}, nil
}

func shellPacket(t *testing.T, conn net.Conn, kind byte, data []byte) {
	t.Helper()
	frame := make([]byte, 5+len(data))
	frame[0] = kind
	binary.LittleEndian.PutUint32(frame[1:5], uint32(len(data)))
	copy(frame[5:], data)
	_, err := conn.Write(frame)
	require.NoError(t, err)
}

func watchdogListener(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { listener.Close() })
	require.NoError(t, listener.(*net.TCPListener).SetDeadline(time.Now().Add(6*time.Second)))
	t.Setenv("QUACK_TEST_KEEPALIVE_ADDRESS", listener.Addr().String())
	return listener
}
