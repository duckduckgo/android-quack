package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/android"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTUIStartupRequiresTerminalOutsideAgentAndCI(t *testing.T) {
	cases := []struct {
		name     string
		terminal bool
		agent    string
		ci       string
		want     bool
	}{
		{"terminal", true, "", "", true},
		{"no terminal", false, "", "", false},
		{"agent", true, "codex", "", false},
		{"agent false", true, "false", "", false},
		{"agent zero", true, "0", "", false},
		{"CI", true, "", "true", false},
		{"CI one", true, "", "1", false},
		{"CI other value", true, "", "build", false},
		{"CI false", true, "", "false", true},
		{"CI zero", true, "", "0", true},
		{"CI uppercase false", true, "", "FALSE", false},
		{"CI padded false", true, "", " false ", false},
		{"agent with CI disabled", true, "codex", "false", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"AI_AGENT": tc.agent, "CI": tc.ci}
			getenv := func(name string) string { return env[name] }

			got := opensTUI(tc.terminal, getenv)

			assert.Equal(t, tc.want, got)
		})
	}
}

func TestActionListingIgnoresBrokenLocalRecipes(t *testing.T) {
	cases := []struct {
		name    string
		command []string
	}{
		{"actions", []string{"actions"}},
		{"list action", []string{"list", "--kind", "action"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(project, ".quack"), 0700))
			require.NoError(
				t,
				os.WriteFile(
					filepath.Join(project, ".quack", "config.toml"),
					[]byte("[[recipes]]\napp = '.*'\nfiles = ['recipes.ts']\n"),
					0600,
				),
			)
			require.NoError(t, os.WriteFile(filepath.Join(project, ".quack", "recipes.ts"), []byte("export const ="), 0600))
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv(android.SerialEnvironment, "ignored-by-explicit-device")
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			defer listener.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			request := make(chan string, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					request <- err.Error()
					return
				}
				defer conn.Close()
				stop := context.AfterFunc(ctx, func() {
					conn.Close()
				})
				defer stop()
				// The CLI workflow uses a local ADB peer; protocol negotiation cases
				// belong to the Android adapter tests.
				for range 2 {
					prefix := make([]byte, 4)
					if _, err := io.ReadFull(conn, prefix); err != nil {
						request <- err.Error()
						return
					}
					length, err := strconv.ParseUint(string(prefix), 16, 16)
					if err != nil {
						request <- err.Error()
						return
					}
					if _, err := io.CopyN(io.Discard, conn, int64(length)); err != nil {
						request <- err.Error()
						return
					}
					if _, err := conn.Write([]byte("OKAY")); err != nil {
						request <- err.Error()
						return
					}
				}
				_, err = conn.Write([]byte("{\"hello\":{\"protocol\":1,\"app\":{\"package\":\"com.example.debug\"}}}\n"))
				if err != nil {
					request <- err.Error()
					return
				}
				line, err := bufio.NewReader(conn).ReadString('\n')
				if err != nil {
					request <- err.Error()
					return
				}
				_, err = conn.Write(
					[]byte(
						"{\"result\":{\"capabilities\":[{\"id\":\"inspect\",\"kind\":\"action\",\"description\":\"Inspect settings\",\"params\":[]}]}}\n",
					),
				)
				if err != nil {
					request <- err.Error()
					return
				}
				request <- line
			}()
			dir := t.TempDir()
			script := `#!/bin/sh
case "$*" in
  'devices -l') printf 'List of devices attached\nphone\tdevice\n' ;;
  '-s phone shell getprop ro.product.model') printf 'Phone\n' ;;
  '-s phone shell cmd package query-receivers --components --user current -a com.duckduckgo.quack.WAKE') printf 'com.example.debug/.QuackReceiver\n' ;;
  '-s phone shell cmd activity get-current-user') printf '0\n' ;;
  '-s phone shell am broadcast -a com.duckduckgo.quack.WAKE -p com.example.debug --include-stopped-packages') printf 'Broadcast completed\n' ;;
  *) exit 1 ;;
esac
`
			err = os.WriteFile(filepath.Join(dir, "adb"), []byte(script), 0700)
			require.NoError(t, err)
			t.Setenv("PATH", dir)
			t.Setenv("ANDROID_ADB_SERVER_PORT", strings.Split(listener.Addr().String(), ":")[1])
			t.Setenv("ADB_SERVER_SOCKET", "")
			var stdout, stderr bytes.Buffer

			status := run(ctx, append(tc.command, []string{
				"--project", project,
				"inspect",
				"--output",
				"json",
				"--device",
				"phone",
				"--app",
				"com.example.debug",
			}...), &stdout, &stderr)

			assert.Equal(t, 0, status)
			assert.Empty(t, stderr.String())
			assert.Equal(
				t,
				`{"type":"catalog","device":"phone","app":"com.example.debug","capabilities":[{"name":"inspect","kind":"action","description":"Inspect settings","source":"com.example.debug","parameters":[]}]}
`,
				stdout.String(),
			)
			select {
			case got := <-request:
				assert.Equal(t, "{\"method\":\"list_capabilities\"}\n", got)
			case <-ctx.Done():
				t.Fatal("catalog peer did not complete")
			}
		})
	}
}

func TestDevicesCommandPrintsCanonicalStates(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
case "$*" in
 'devices -l') printf 'List of devices attached\nlocked\tunauthorized\ngone\toffline\nphone\tdevice\nunknown\tfuture-state\n' ;;
 '-s phone shell getprop ro.product.model') printf 'Phone\n' ;;
 '-s phone shell cmd package query-receivers --components --user current -a com.duckduckgo.quack.WAKE') printf 'com.example.debug/.QuackReceiver\n' ;;
 *) exit 1 ;;
esac
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "adb"), []byte(script), 0700))
	t.Setenv("PATH", dir)
	var stdout, stderr bytes.Buffer

	status := run(context.Background(), []string{
		"devices",
		"--output",
		"json",
	}, &stdout, &stderr)

	assert.Equal(t, 0, status)
	assert.Empty(t, stderr.String())
	assert.JSONEq(t, `{"type":"devices","devices":[
 {"serial":"gone","state":"offline","model":"","packages":[]},
 {"serial":"locked","state":"unauthorized","model":"","packages":[]},
 {"serial":"phone","state":"ready","model":"Phone","packages":["com.example.debug"]},
 {"serial":"unknown","state":"unavailable","model":"","packages":[]}
 ]}`, stdout.String())
}

func TestInvalidCLIInputDoesNotDiscover(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			"empty explicit device",
			[]string{
				"actions",
				"--device",
				"",
			},
			"--device must be nonempty",
		},
		{
			"empty explicit root",
			[]string{
				"actions",
				"--project",
				"",
			},
			"--project must be nonempty",
		},
		{
			"missing action",
			[]string{
				"run",
			},
			"run requires an action name",
		},
		{
			"malformed assignment",
			[]string{
				"run",
				"inspect",
				"password",
			},
			"expected an argument in name=value form",
		},
		{
			"duplicate argument",
			[]string{
				"run",
				"inspect",
				"token=one",
				"token=two",
			},
			"supply \"token\" only once",
		},
		{
			"unsupported command",
			[]string{
				"unknown",
			},
			"unknown command; use quack --help",
		},
		{
			"unexpected argument",
			[]string{
				"devices",
				"extra",
			},
			"expected no positional arguments",
		},
		{
			"unbounded timeout",
			[]string{
				"devices",
				"--timeout",
				"0",
			},
			"--timeout must be a positive duration",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			status := run(context.Background(), tc.args, &stdout, &stderr)

			assert.Equal(t, 2, status)
			assert.Empty(t, stdout.String())
			assert.Equal(t, "error: "+tc.want+"\n", stderr.String())
		})
	}
}

func TestActionsCommandReportsTargetSelectionFailure(t *testing.T) {
	dir := t.TempDir()
	err := os.WriteFile(
		filepath.Join(dir, "adb"),
		[]byte("#!/bin/sh\nprintf 'List of devices attached\\nlocked\\tunauthorized\\n'\n"),
		0700,
	)
	require.NoError(t, err)
	t.Setenv("PATH", dir)
	var stdout, stderr bytes.Buffer

	status := run(context.Background(), []string{
		"actions",
		"--device",
		"locked",
		"--app",
		"com.example.debug",
	}, &stdout, &stderr)

	assert.Equal(t, 1, status)
	assert.Empty(t, stdout.String())
	assert.Equal(
		t,
		"error: device unavailable; connect it and authorize USB debugging\n  device filter \"locked\" from explicit device\n  device \"locked\": unauthorized; apps []\n",
		stderr.String(),
	)
}

func TestTargetProblemDiagnostics(t *testing.T) {
	cases := []struct {
		name    string
		problem domain.TargetError
		want    string
	}{
		{
			"missing",
			domain.TargetError{
				Code: domain.NoTarget,
			},
			"no target matches; connect a ready device with a Quack-enabled app and check --device and --app",
		},
		{
			"unavailable",
			domain.TargetError{
				Code: domain.UnavailableTarget,
			},
			"device unavailable; connect it and authorize USB debugging",
		},
		{
			"ambiguous",
			domain.TargetError{
				Code: domain.AmbiguousTarget,
				Candidates: []domain.Target{
					{
						Serial:  "phone",
						Package: "com.example.debug",
					},
				},
			},
			"multiple targets match; select one with --device SERIAL and --app PACKAGE\n  --device \"phone\" --app \"com.example.debug\"",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := diagnostic(&tc.problem)

			assert.Equal(t, tc.want, got)
		})
	}
}

func TestCatalogOutputPreservesAllMetadataAndDefaultValues(t *testing.T) {
	empty, err := domain.StringValue("")
	require.NoError(t, err)
	list, err := domain.StringListValue(nil)
	require.NoError(t, err)
	integer, err := domain.IntValue(0)
	require.NoError(t, err)
	double, err := domain.DoubleValue(math.Copysign(0, -1))
	require.NoError(t, err)
	specs := []domain.ParameterSpec{
		{
			Name:        "title",
			Description: "Display title",
			Kind:        domain.StringKind,
			Required:    true,
			Default:     empty,
			Hints: []string{
				"suggestion",
				"",
			},
			Environment: "TITLE",
		},
		{
			Name:    "limit",
			Kind:    domain.LongKind,
			Default: domain.LongValue(math.MaxInt64),
		},
		{
			Name:    "tags",
			Kind:    domain.StringListKind,
			Default: list,
		},
		{
			Name: "mode",
			Kind: domain.EnumKind,
			Choices: []string{
				"",
				"full",
			},
		},
		{
			Name:    "enabled",
			Kind:    domain.BoolKind,
			Default: domain.BoolValue(false),
		},
		{
			Name:    "count",
			Kind:    domain.IntKind,
			Default: integer,
		},
		{
			Name:    "ratio",
			Kind:    domain.DoubleKind,
			Default: double,
		},
	}
	parameters := make([]domain.Parameter, 0, len(specs))
	for _, spec := range specs {
		p, err := domain.NewParameter(spec)
		require.NoError(t, err)
		parameters = append(parameters, p)
	}
	id, err := domain.NewCapabilityID(domain.ActionKind, "inspect")
	require.NoError(t, err)
	action, err := domain.NewCapability(domain.CapabilitySpec{
		ID:          id,
		Description: "Inspect settings",
		Source:      "com.example.debug",
		Parameters:  parameters,
	})
	require.NoError(t, err)
	catalog, err := domain.NewCatalog([]domain.Capability{
		action,
	})
	require.NoError(t, err)
	target := domain.Target{
		Serial:  "phone",
		Package: "com.example.debug",
	}
	var output bytes.Buffer
	want := []capabilityOutput{
		{
			Name:        "inspect",
			Kind:        domain.ActionKind,
			Description: "Inspect settings",
			Source:      "com.example.debug",
			Parameters: []parameterOutput{
				{
					Name:        "title",
					Description: "Display title",
					Kind:        domain.StringKind,
					Required:    true,
					Default:     "",
					Choices:     []string{},
					Hints: []string{
						"suggestion",
						"",
					},
					Environment: "TITLE",
				},
				{
					Name:    "limit",
					Kind:    domain.LongKind,
					Default: json.Number("9223372036854775807"),
					Choices: []string{},
					Hints:   []string{},
				},
				{
					Name:    "tags",
					Kind:    domain.StringListKind,
					Default: []any{},
					Choices: []string{},
					Hints:   []string{},
				},
				{
					Name: "mode",
					Kind: domain.EnumKind,
					Choices: []string{
						"",
						"full",
					},
					Hints: []string{},
				},
				{
					Name:    "enabled",
					Kind:    domain.BoolKind,
					Default: false,
					Choices: []string{},
					Hints:   []string{},
				},
				{
					Name:    "count",
					Kind:    domain.IntKind,
					Default: json.Number("0"),
					Choices: []string{},
					Hints:   []string{},
				},
				{
					Name:    "ratio",
					Kind:    domain.DoubleKind,
					Default: json.Number("-0"),
					Choices: []string{},
					Hints:   []string{},
				},
			},
		},
	}

	err = writeCatalog(&output, target, catalog)

	require.NoError(t, err)
	var got struct {
		Device       string
		App          string
		Capabilities []capabilityOutput
	}
	decoder := json.NewDecoder(strings.NewReader(output.String()))
	decoder.UseNumber()
	require.NoError(t, decoder.Decode(&got))
	assert.Equal(t, "phone", got.Device)
	assert.Equal(t, "com.example.debug", got.App)
	assert.Equal(t, want, got.Capabilities)
}

func TestRunActionStreamsJSONLInOrderWithExactNumbers(t *testing.T) {
	client := &actionClient{
		catalog: actionCatalog(t),
		outcome: domain.Outcome{
			Status:  domain.RunOK,
			Remote:  domain.RemoteReplied,
			Message: "done",
			Data:    json.RawMessage(`18446744073709551617`),
		},
	}
	app := runner.Runner{
		Catalog:  client,
		Executor: client,
	}
	var stdout, stderr bytes.Buffer
	p := presentation{
		stdout: &stdout,
		stderr: &stderr,
		jsonl:  true,
	}

	status := p.runAction(context.Background(), app, domain.Invocation{
		Name: "inspect",
	}, nil)

	assert.Equal(t, 0, status)
	assert.Equal(t, `{"type":"invocation","device":"phone","app":"com.example.debug","kind":"action","name":"inspect","arguments":{}}
{"type":"log","message":"started","data":1.000000000000000001e-20}
{"type":"outcome","status":"ok","remote":"replied","message":"done","data":18446744073709551617}
`, stdout.String())
	assert.Empty(t, stderr.String())
}

func TestRunActionPresentsHumanCancellationOutcome(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &actionClient{
		catalog: actionCatalog(t),
		cancel:  cancel,
	}
	app := runner.Runner{
		Catalog:  client,
		Executor: client,
	}
	var stdout, stderr bytes.Buffer
	p := presentation{
		stdout: &stdout,
		stderr: &stderr,
	}

	status := p.runAction(ctx, app, domain.Invocation{
		Name: "inspect",
	}, nil)

	assert.Equal(t, 130, status)
	assert.Equal(t, "canceled [unknown]: context canceled\n", stdout.String())
	assert.Equal(
		t,
		"quack run --device phone --app com.example.debug --kind action inspect\nstarted\n1.000000000000000001e-20\n",
		stderr.String(),
	)
}
