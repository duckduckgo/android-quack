package protocol_test

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/protocol"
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
