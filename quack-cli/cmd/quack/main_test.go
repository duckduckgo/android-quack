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

func TestDevicesCommandReportsMissingADB(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	var stdout, stderr bytes.Buffer

	status := run(context.Background(), []string{"devices", "--output", "json"}, &stdout, &stderr)

	assert.Equal(t, 1, status)
	assert.Empty(t, stdout.String())
	var record diagnosticOutput
	require.NoError(t, json.Unmarshal(stderr.Bytes(), &record))
	assert.Equal(t, "adb_missing", record.Code)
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
				"list",
				"--device",
				"",
			},
			"error[usage]: --device must be nonempty",
		},
		{
			"empty explicit root",
			[]string{
				"list",
				"--project",
				"",
			},
			"error[usage]: --project must be nonempty",
		},
		{
			"missing action",
			[]string{
				"run",
			},
			"error[usage]: run requires an action name",
		},
		{
			"malformed assignment",
			[]string{
				"run",
				"inspect",
				"password",
			},
			"error[malformed_argument]: expected an argument in name=value form",
		},
		{
			"duplicate argument",
			[]string{
				"run",
				"inspect",
				"token=one",
				"token=two",
			},
			"error[duplicate_argument]: supply \"token\" only once",
		},
		{
			"unsupported command",
			[]string{
				"unknown",
			},
			"error[usage]: unknown command; use quack --help",
		},
		{
			"unexpected argument",
			[]string{
				"devices",
				"extra",
			},
			"error[usage]: expected no positional arguments",
		},
		{
			"negative timeout",
			[]string{
				"devices",
				"--timeout",
				"-1s",
			},
			"error[usage]: --timeout must be a duration of 0 or more",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			status := run(context.Background(), tc.args, &stdout, &stderr)

			assert.Equal(t, 2, status)
			assert.Empty(t, stdout.String())
			assert.Equal(t, tc.want+"\n", stderr.String())
		})
	}
}

// fakeADB puts an adb on PATH that prints listing for `adb devices -l` and
// answers device queries for the ready serials in apps. An empty listing
// leaves adb off PATH.
func fakeADB(t *testing.T, listing string, apps map[string]string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if listing == "" {
		return
	}
	script := "#!/bin/sh\ncase \"$*\" in\n 'devices -l') printf '" + listing + "' ;;\n"
	for serial, receivers := range apps {
		script += " '-s " + serial + " shell getprop ro.product.model') printf 'Pixel\\n' ;;\n"
		script += " '-s " + serial + " shell cmd package query-receivers --components --user current -a com.duckduckgo.quack.WAKE') printf '" + receivers + "' ;;\n"
	}
	script += " *) echo 'error: device unauthorized' >&2; exit 1 ;;\nesac\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "adb"), []byte(script), 0700))
}

func TestTargetProblemsNameTheCaseAndFix(t *testing.T) {
	const header = `List of devices attached\n`
	cases := []struct {
		name    string
		listing string
		apps    map[string]string
		args    []string // NAME=value entries set the environment instead
		want    string
		code    string
	}{
		{
			"adb missing",
			"",
			nil,
			nil,
			"adb not found; install Android SDK platform-tools and put adb on your PATH\n  adb devices -l: exec: \"adb\": executable file not found in $PATH",
			"adb_missing",
		},
		{
			"adb failing",
			`* daemon not running\ngarbage\n`,
			nil,
			nil,
			"couldn't list devices; try adb kill-server\n  malformed adb device listing: \"garbage\"",
			"adb_failed",
		},
		{
			"adb daemon failing",
			`* daemon not running\nerror: cannot connect to daemon\n' >&2; exit 1; printf '`,
			nil,
			nil,
			"couldn't list devices; try adb kill-server\n  adb devices -l: exit status 1: * daemon not running\n  error: cannot connect to daemon",
			"adb_failed",
		},
		{
			"no devices",
			header,
			nil,
			nil,
			"no devices found; start an emulator or connect a phone with USB debugging on",
			"no_devices",
		},
		{
			"unauthorized",
			header + `R58M12345\tunauthorized usb:1-1 transport_id:2\n`,
			nil,
			nil,
			"R58M12345 is unauthorized\n  device \"R58M12345\": unauthorized; accept the USB debugging prompt on the device",
			"device_unauthorized",
		},
		{
			"offline",
			header + `emulator-5554\toffline transport_id:1\n`,
			nil,
			nil,
			"emulator-5554 is offline\n  device \"emulator-5554\": offline; reconnect it, or restart adb with adb kill-server",
			"device_offline",
		},
		{
			"query failed",
			header + `emulator-5554\tdevice product:sdk model:Pixel transport_id:1\n`,
			nil,
			nil,
			"couldn't query emulator-5554\n  device \"emulator-5554\": unavailable; android read model [emulator-5554 ]: adb -s emulator-5554 shell getprop ro.product.model: exit status 1: error: device unauthorized",
			"device_query_failed",
		},
		{
			"device in recovery",
			header + `emulator-5554\trecovery usb:1-1 transport_id:1\n`,
			nil,
			nil,
			"emulator-5554 is not ready\n  device \"emulator-5554\": recovery; wait for it to boot into Android, or check its USB connection and permissions",
			"device_query_failed",
		},
		{
			"device without USB permissions",
			header + `0123456789ABCDEF\tno permissions (user in plugdev group; are your udev rules wrong?); see [http://developer.android.com/tools/device.html] usb:1-1\n`,
			nil,
			nil,
			"0123456789ABCDEF is not ready\n  device \"0123456789ABCDEF\": no permissions (user in plugdev group; are your udev rules wrong?); see [http://developer.android.com/tools/device.html]; wait for it to boot into Android, or check its USB connection and permissions",
			"device_query_failed",
		},
		{
			"no app",
			header + `emulator-5554\tdevice product:sdk model:Pixel transport_id:1\n`,
			map[string]string{"emulator-5554": `No receivers found\n`},
			nil,
			"no app with Quack found on emulator-5554\n  device \"emulator-5554\": ready; install a debug build that includes com.duckduckgo:android-quack",
			"no_app",
		},
		{
			"mixed devices name the commonest blocker",
			header + `emulator-5554\tdevice transport_id:1\nemulator-5556\tdevice transport_id:3\nR58M12345\tunauthorized transport_id:2\n`,
			map[string]string{"emulator-5554": ``, "emulator-5556": ``},
			nil,
			"no app with Quack found on 2 devices\n" +
				"  device \"emulator-5554\": ready; install a debug build that includes com.duckduckgo:android-quack\n" +
				"  device \"emulator-5556\": ready; install a debug build that includes com.duckduckgo:android-quack\n" +
				"  device \"R58M12345\": unauthorized; accept the USB debugging prompt on the device",
			"no_app",
		},
		{
			"device filter",
			header + `emulator-5554\tdevice transport_id:1\n`,
			map[string]string{"emulator-5554": `com.example.debug/.QuackReceiver\n`},
			[]string{"--device", "R58M12345"},
			"no device matches --device R58M12345; check --device, --app and ANDROID_SERIAL against the devices below\n" +
				"  device \"emulator-5554\": ready; apps [\"com.example.debug\"]",
			"no_target",
		},
		{
			"environment device filter",
			header + `emulator-5554\tdevice transport_id:1\n`,
			map[string]string{"emulator-5554": `com.example.debug/.QuackReceiver\n`},
			[]string{"ANDROID_SERIAL=R58M12345"},
			"no device matches ANDROID_SERIAL=R58M12345; check --device, --app and ANDROID_SERIAL against the devices below\n" +
				"  device filter \"R58M12345\" from ANDROID_SERIAL\n" +
				"  device \"emulator-5554\": ready; apps [\"com.example.debug\"]",
			"no_target",
		},
		{
			"app filter",
			header + `emulator-5554\tdevice transport_id:1\n`,
			map[string]string{"emulator-5554": `com.example.debug/.QuackReceiver\n`},
			[]string{"--app", "com.example.other"},
			"no app matches --app com.example.other on emulator-5554; check --device, --app and ANDROID_SERIAL against the devices below\n" +
				"  device \"emulator-5554\": ready; apps [\"com.example.debug\"]",
			"no_target",
		},
		{
			"app filter typo beside a device without apps",
			header + `emulator-5554\tdevice transport_id:1\nemulator-5556\tdevice transport_id:3\n`,
			map[string]string{"emulator-5554": `com.example.debug/.QuackReceiver\n`, "emulator-5556": `No receivers found\n`},
			[]string{"--app", "com.example.debgu"},
			"no app matches --app com.example.debgu on emulator-5554; check --device, --app and ANDROID_SERIAL against the devices below\n" +
				"  device \"emulator-5554\": ready; apps [\"com.example.debug\"]\n" +
				"  device \"emulator-5556\": ready; install a debug build that includes com.duckduckgo:android-quack",
			"no_target",
		},
		{
			"app filter typo beside an unauthorized device",
			header + `emulator-5554\tdevice transport_id:1\nR58M12345\tunauthorized transport_id:2\n`,
			map[string]string{"emulator-5554": `com.example.debug/.QuackReceiver\n`},
			[]string{"--app", "com.example.nope"},
			"no app matches --app com.example.nope on emulator-5554; check --device, --app and ANDROID_SERIAL against the devices below\n" +
				"  device \"emulator-5554\": ready; apps [\"com.example.debug\"]\n" +
				"  device \"R58M12345\": unauthorized; accept the USB debugging prompt on the device",
			"no_target",
		},
	}
	for _, tc := range cases {
		for _, command := range [][]string{{"list"}, {"run", "app.greet"}} {
			t.Run(tc.name+"/"+command[0], func(t *testing.T) {
				fakeADB(t, tc.listing, tc.apps)
				t.Setenv(android.SerialEnvironment, "")
				args := append([]string{}, command...)
				for _, arg := range tc.args {
					if name, value, ok := strings.Cut(arg, "="); ok {
						t.Setenv(name, value)
					} else {
						args = append(args, arg)
					}
				}
				var stdout, stderr bytes.Buffer

				status := run(context.Background(), args, &stdout, &stderr)

				assert.Equal(t, 1, status)
				assert.Empty(t, stdout.String())
				assert.Equal(t, "error["+tc.code+"]: "+tc.want+"\n", stderr.String())

				stdout.Reset()
				stderr.Reset()
				status = run(context.Background(), append(args, "--output", "json"), &stdout, &stderr)

				assert.Equal(t, 1, status)
				var record diagnosticOutput
				require.NoError(t, json.Unmarshal(stderr.Bytes(), &record))
				assert.Equal(t, tc.code, record.Code)
				assert.Equal(t, tc.want, record.Message)
			})
		}
	}
}

func TestTargetProblemDiagnostics(t *testing.T) {
	cases := []struct {
		name    string
		problem domain.TargetError
		want    string
	}{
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
			Request: domain.RequestAnswered,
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

	status := p.runAction(context.Background(), time.Minute, time.Minute, app, domain.Invocation{
		Name: "inspect",
	}, nil)

	assert.Equal(t, 0, status)
	assert.Equal(t, `{"type":"invocation","device":"phone","app":"com.example.debug","kind":"action","name":"inspect","arguments":{}}
{"type":"log","message":"started","data":1.000000000000000001e-20}
{"type":"outcome","status":"ok","request":"answered","message":"done","data":18446744073709551617}
`, stdout.String())
	assert.Empty(t, stderr.String())
}

func TestRunTimeoutDoesNotLimitExecution(t *testing.T) {
	client := &actionClient{
		catalog:  actionCatalog(t),
		outcome:  domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered, Message: "done"},
		duration: 200 * time.Millisecond,
	}
	app := runner.Runner{Catalog: client, Executor: client}
	var stdout, stderr bytes.Buffer
	p := presentation{stdout: &stdout, stderr: &stderr}

	status := p.runAction(context.Background(), 50*time.Millisecond, time.Minute, app, domain.Invocation{Name: "inspect"}, nil)

	assert.Equal(t, 0, status)
	assert.Equal(t, "done\n", stdout.String())
}

func TestRunTimeoutCancelsALongerRun(t *testing.T) {
	client := &actionClient{catalog: actionCatalog(t), duration: time.Minute}
	app := runner.Runner{Catalog: client, Executor: client}
	var stdout, stderr bytes.Buffer
	p := presentation{stdout: &stdout, stderr: &stderr}

	status := p.runAction(context.Background(), time.Minute, 50*time.Millisecond, app, domain.Invocation{Name: "inspect"}, nil)

	assert.Equal(t, 1, status)
	assert.Equal(t, "canceled: context deadline exceeded · the app may have run the action\n", stdout.String())
}

func TestZeroRunTimeoutLetsARunOutliveTheTimeout(t *testing.T) {
	client := &actionClient{
		catalog:  actionCatalog(t),
		outcome:  domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered, Message: "done"},
		duration: 200 * time.Millisecond,
	}
	app := runner.Runner{Catalog: client, Executor: client}
	var stdout, stderr bytes.Buffer
	p := presentation{stdout: &stdout, stderr: &stderr}

	status := p.runAction(context.Background(), 50*time.Millisecond, 0, app, domain.Invocation{Name: "inspect"}, nil)

	assert.Equal(t, 0, status)
	assert.Equal(t, "done\n", stdout.String())
}

func TestZeroTimeoutDoesNotLimitPreparation(t *testing.T) {
	client := &actionClient{
		catalog:          actionCatalog(t),
		outcome:          domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered, Message: "done"},
		describeDuration: 50 * time.Millisecond,
	}
	app := runner.Runner{Catalog: client, Executor: client}
	var stdout, stderr bytes.Buffer
	p := presentation{stdout: &stdout, stderr: &stderr}

	status := p.runAction(context.Background(), 0, 0, app, domain.Invocation{Name: "inspect"}, nil)

	assert.Equal(t, 0, status)
	assert.Equal(t, "done\n", stdout.String())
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

	status := p.runAction(ctx, time.Minute, time.Minute, app, domain.Invocation{
		Name: "inspect",
	}, nil)

	assert.Equal(t, 130, status)
	assert.Equal(t, "canceled: context canceled · the app may have run the action\n", stdout.String())
	assert.Equal(
		t,
		"started\n1.000000000000000001e-20\n",
		stderr.String(),
	)
}
