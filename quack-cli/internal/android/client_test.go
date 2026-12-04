package android_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/android"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiscoveryIncludesUnavailableDevicesAndDeduplicatesApps(t *testing.T) {
	client := adbFixture(t)

	devices, err := client.Discover(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []domain.Device{
		{
			Serial: "ready",
			State:  domain.DeviceReady,
			Model:  "Pixel",
			Packages: []string{
				"com.example.app",
			},
		},
		{
			Serial: "off",
			State:  domain.DeviceOffline,
		},
		{
			Serial: "locked",
			State:  domain.DeviceUnauthorized,
		},
	}, devices)
}

func TestDiscoveryReportsFailedPackageQueryOnItsDevice(t *testing.T) {
	client := adbFixture(t)
	t.Setenv("QUACK_TEST_DEVICES", "List of devices attached\nready device\nhealthy device")
	t.Setenv("QUACK_TEST_PACKAGES_FAIL", "1")

	devices, err := client.Discover(context.Background())

	require.NoError(t, err)
	require.Len(t, devices, 2)
	assert.Equal(t, "ready", devices[0].Serial)
	assert.Equal(t, domain.DeviceUnavailable, devices[0].State)
	assert.Empty(t, devices[0].Model)
	assert.Contains(t, devices[0].Problem, "discover apps")
	assert.Equal(t, domain.Device{
		Serial:   "healthy",
		State:    domain.DeviceReady,
		Model:    "Pixel",
		Packages: []string{"com.example.app"},
	}, devices[1])
}

func TestDiscoveryRejectsMalformedDeviceListing(t *testing.T) {
	client := adbFixture(t)
	t.Setenv("QUACK_TEST_DEVICES", "not a device listing")

	_, err := client.Discover(context.Background())

	var problem *android.Error
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, "discover devices", problem.Op)
	var target *domain.TargetError
	require.ErrorAs(t, err, &target)
	assert.Equal(t, domain.AdbFailed, target.Code)
	assert.Equal(t, `android discover devices [ ]: malformed adb device listing: "not a device listing"`, err.Error())
}

func TestDiscoveryReportsMissingADB(t *testing.T) {
	for name, executable := range map[string]string{
		"configured path": filepath.Join(t.TempDir(), "adb"),
		"PATH lookup":     "",
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("PATH", t.TempDir())
			client := android.Client{ADB: executable}

			_, err := client.Discover(context.Background())

			var target *domain.TargetError
			require.ErrorAs(t, err, &target)
			assert.Equal(t, domain.AdbMissing, target.Code)
		})
	}
}

func TestCanceledDiscoveryIsNotAnADBFailure(t *testing.T) {
	client := adbFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := client.Discover(ctx)

	require.ErrorIs(t, err, context.Canceled)
	var target *domain.TargetError
	assert.False(t, errors.As(err, &target))
}

func TestDescribeReturnsCatalogAndAppVersionAndReleasesSocket(t *testing.T) {
	client := adbFixture(t)
	request := make(chan string, 1)
	disconnected := make(chan bool, 1)
	serveApp(t, func(conn net.Conn) {
		fmt.Fprintln(conn, `{"hello":{"protocol":1,"app":{"package":"com.example.app","version":"2.4.0"}}}`)
		line, err := bufio.NewReader(conn).ReadString('\n')
		if err != nil {
			request <- err.Error()
			return
		}
		request <- line
		fmt.Fprintln(conn, `{"result":{"capabilities":[{"id":"app.greet","kind":"action","description":"Greeting","params":[]}]}}`)
		_, err = conn.Read(make([]byte, 1))
		disconnected <- errors.Is(err, io.EOF)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	description, err := client.Describe(ctx, domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	require.NoError(t, err)
	assert.Equal(t, "{\"method\":\"list_capabilities\"}\n", <-request)
	require.Len(t, description.Catalog.All(), 1)
	assert.Equal(t, "app.greet", description.Catalog.All()[0].ID().Name())
	assert.Equal(t, "2.4.0", description.AppVersion)
	assert.True(t, <-disconnected)
}

func TestDescribeReleasesResourcesAfterIncompatibleHello(t *testing.T) {
	client := adbFixture(t)
	disconnected := make(chan bool, 1)
	serveApp(t, func(conn net.Conn) {
		fmt.Fprintln(conn, `{"hello":{"protocol":99,"app":{"package":"com.example.app"}}}`)
		_, err := conn.Read(make([]byte, 1))
		disconnected <- errors.Is(err, io.EOF)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	description, err := client.Describe(ctx, domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	var problem *android.Error
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, "negotiate protocol", problem.Op)
	assert.Empty(t, description.Catalog.All())
	assert.True(t, <-disconnected)
}

func TestDescribeReleasesResourcesAfterInvalidCatalog(t *testing.T) {
	client := adbFixture(t)
	disconnected := make(chan bool, 1)
	serveApp(t, func(conn net.Conn) {
		fmt.Fprintln(conn, `{"hello":{"protocol":1,"app":{"package":"com.example.app","version":"2.4.0"}}}`)
		_, _ = bufio.NewReader(conn).ReadString('\n')
		fmt.Fprintln(conn, `{"result":{"capabilities":null}}`)
		_, err := conn.Read(make([]byte, 1))
		disconnected <- errors.Is(err, io.EOF)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	description, err := client.Describe(ctx, domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	var problem *android.Error
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, "translate catalog", problem.Op)
	assert.Equal(t, runner.Description{}, description)
	assert.True(t, <-disconnected)
}

func TestDescribeCancellationClosesSocket(t *testing.T) {
	client := adbFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	disconnected := make(chan bool, 1)
	serveApp(t, func(conn net.Conn) {
		cancel()
		_, err := conn.Read(make([]byte, 1))
		// Closing before the client reads OKAY can reset TCP instead of sending EOF.
		disconnected <- errors.Is(err, io.EOF) || errors.Is(err, syscall.ECONNRESET)
	})

	description, err := client.Describe(ctx, domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	assert.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, description.Catalog.All())
	assert.True(t, <-disconnected)
}

func TestDescribeReleasesSocketAfterADBHandshakeFailure(t *testing.T) {
	cases := []struct {
		name    string
		reply   string
		message string
	}{
		{
			"rejected transport",
			"FAIL000eno such device",
			"ADB rejected service: no such device",
		},
		{
			"malformed status",
			"WHAT",
			`invalid ADB status "WHAT"`,
		},
		{
			"malformed failure length",
			"FAILoops",
			`invalid ADB failure length "oops"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := adbFixture(t)
			disconnected := make(chan bool, 1)
			serveADB(t, func(conn net.Conn) {
				assertADBRequest(t, conn, "host:transport:ready")
				_, _ = io.WriteString(conn, tc.reply)
				_, err := conn.Read(make([]byte, 1))
				disconnected <- errors.Is(err, io.EOF)
			})

			description, err := client.Describe(context.Background(), domain.Target{
				Serial:  "ready",
				Package: "com.example.app",
			})

			var problem *android.Error
			require.ErrorAs(t, err, &problem)
			assert.Equal(t, "select ADB transport", problem.Op)
			assert.EqualError(t, problem.Cause, tc.message)
			assert.Empty(t, description.Catalog.All())
			assert.True(t, <-disconnected)
		})
	}
}

func TestDescribeReportsEOFDuringADBHandshake(t *testing.T) {
	client := adbFixture(t)
	serveADB(t, func(conn net.Conn) {
		assertADBRequest(t, conn, "host:transport:ready")
		_, _ = io.WriteString(conn, "OK")
	})

	_, err := client.Describe(context.Background(), domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	var problem *android.Error
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, "select ADB transport", problem.Op)
	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
}

func TestStartupCancellationClosesRejectedSocket(t *testing.T) {
	client := adbFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	disconnected := make(chan bool, 1)
	serveADB(t, func(conn net.Conn) {
		assertADBRequest(t, conn, "host:transport:ready")
		_, _ = io.WriteString(conn, "OKAY")
		assertADBRequest(t, conn, "localabstract:com.example.app.quack.0")
		_, _ = io.WriteString(conn, "FAIL000aclosed app")
		_, err := conn.Read(make([]byte, 1))
		disconnected <- errors.Is(err, io.EOF)
		cancel()
	})

	_, err := client.Describe(ctx, domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	assert.ErrorIs(t, err, context.Canceled)
	assert.True(t, <-disconnected)
}

func TestDescribeCancellationClosesSocketDuringTransportNegotiation(t *testing.T) {
	client := adbFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	disconnected := make(chan bool, 1)
	serveADB(t, func(conn net.Conn) {
		assertADBRequest(t, conn, "host:transport:ready")
		cancel()
		_, err := conn.Read(make([]byte, 1))
		disconnected <- errors.Is(err, io.EOF)
	})

	description, err := client.Describe(ctx, domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	assert.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, description.Catalog.All())
	assert.True(t, <-disconnected)
}

func TestDescribeRejectsUnsupportedADBServerSocket(t *testing.T) {
	client := adbFixture(t)
	t.Setenv("ADB_SERVER_SOCKET", "localfilesystem:/tmp/adb.sock")

	_, err := client.Describe(context.Background(), domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	var problem *android.Error
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, "configure ADB server", problem.Op)
	assert.EqualError(
		t,
		problem.Cause,
		"ADB_SERVER_SOCKET is unsupported; unset it and use a local ADB server with ANDROID_ADB_SERVER_PORT",
	)
}

func TestDescribeRejectsInvalidADBServerPort(t *testing.T) {
	for _, port := range []string{
		"0",
		"65536",
		"invalid",
	} {
		t.Run(port, func(t *testing.T) {
			client := adbFixture(t)
			t.Setenv("ANDROID_ADB_SERVER_PORT", port)

			_, err := client.Describe(context.Background(), domain.Target{
				Serial:  "ready",
				Package: "com.example.app",
			})

			var problem *android.Error
			require.ErrorAs(t, err, &problem)
			assert.Equal(t, "configure ADB server", problem.Op)
			assert.EqualError(t, problem.Cause, "ANDROID_ADB_SERVER_PORT must be a port number between 1 and 65535")
		})
	}
}

func TestDescribeRejectsInvalidTargetBeforeADB(t *testing.T) {
	client := android.Client{
		ADB: filepath.Join(t.TempDir(), "no-adb"),
	}

	_, err := client.Describe(context.Background(), domain.Target{
		Serial:  "ready",
		Package: "com.example;bad",
	})

	var problem *android.Error
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, "validate target", problem.Op)
}

func adbFixture(t *testing.T) android.Client {
	t.Helper()
	dir := t.TempDir()
	executable, err := os.Executable()
	require.NoError(t, err)
	wrapper := filepath.Join(dir, "adb")
	// The executable path is shell-quoted because the test binary may be in a path with spaces.
	content := "#!/bin/sh\nexec '" + strings.ReplaceAll(executable, "'", "'\\''") + "' -test.run=^TestADBProcess$ -- \"$@\"\n"
	require.NoError(t, os.WriteFile(wrapper, []byte(content), 0700))
	t.Setenv("QUACK_TEST_ADB", "1")
	t.Setenv("GORACE", os.Getenv("GORACE")+" atexit_sleep_ms=0")
	t.Setenv("ADB_SERVER_SOCKET", "")
	t.Setenv("ANDROID_ADB_SERVER_PORT", "5037")
	return android.Client{
		ADB: wrapper,
	}
}

func serveApp(t *testing.T, serve func(conn net.Conn)) {
	t.Helper()
	serveADB(t, func(conn net.Conn) {
		assertADBRequest(t, conn, "host:transport:ready")
		_, _ = io.WriteString(conn, "OKAY")
		assertADBRequest(t, conn, "localabstract:com.example.app.quack.0")
		_, _ = io.WriteString(conn, "OKAY")
		serve(conn)
	})
}

func serveADB(t *testing.T, serve func(conn net.Conn)) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() {
		listener.Close()
	})
	_, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	t.Setenv("ANDROID_ADB_SERVER_PORT", port)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
		serve(conn)
	}()
}

func assertADBRequest(t *testing.T, conn net.Conn, want string) {
	t.Helper()
	var size [4]byte
	_, err := io.ReadFull(conn, size[:])
	if !assert.NoError(t, err) {
		return
	}
	length, err := strconv.ParseUint(string(size[:]), 16, 16)
	if !assert.NoError(t, err) {
		return
	}
	request := make([]byte, int(length))
	_, err = io.ReadFull(conn, request)
	if !assert.NoError(t, err) {
		return
	}
	assert.Equal(t, want, string(request))
}

// TestADBProcess runs as a subprocess and exercises the real command boundary.
func TestADBProcess(t *testing.T) {
	if os.Getenv("QUACK_TEST_ADB") != "1" {
		return
	}
	args := strings.Join(os.Args[stringsIndex(os.Args, "--")+1:], " ")
	switch args {
	case "devices -l":
		if listing := os.Getenv("QUACK_TEST_DEVICES"); listing != "" {
			fmt.Println(listing)
			break
		}
		fmt.Println("List of devices attached\nready device product:pixel\noff offline\nlocked unauthorized")
	case "-s ready shell getprop ro.product.model", "-s healthy shell getprop ro.product.model":
		fmt.Println("Pixel")
	case "-s healthy shell cmd package query-receivers --components --user current -a com.duckduckgo.quack.WAKE":
		fmt.Println("com.example.app/.Wake")
	case "-s ready shell cmd package query-receivers --components --user current -a com.duckduckgo.quack.WAKE":
		if os.Getenv("QUACK_TEST_PACKAGES_FAIL") == "1" {
			fmt.Println("query failed")
			os.Exit(1)
		}
		fmt.Println("com.example.app/.Wake\ncom.example.app/.OtherWake")
	case "-s ready shell am broadcast -a com.duckduckgo.quack.WAKE -p com.example.app --include-stopped-packages":
		if reply := os.Getenv("QUACK_TEST_WAKE_REPLY"); reply != "" {
			fmt.Println(reply)
			break
		}
		fmt.Println("Broadcast completed: result=0")
	case "-s ready shell cmd package query-activities --components --user current -a android.intent.action.MAIN -c android.intent.category.LAUNCHER com.example.app":
		fmt.Println(os.Getenv("QUACK_TEST_LAUNCHERS"))
	case "-s ready shell am start -W --user current -n 'com.example.app/.Main'",
		"-s ready shell am start -W --user current -n 'com.example.app/.Main$Inner'":
		fmt.Println(os.Getenv("QUACK_TEST_OPEN_REPLY"))
	case "-s ready shell am start-foreground-service -n com.example.app/com.duckduckgo.quack.android.QuackService":
		conn, err := net.Dial("tcp", os.Getenv("QUACK_TEST_KEEPALIVE_ADDRESS"))
		if err != nil {
			os.Exit(1)
		}
		defer conn.Close()
		fmt.Fprintln(conn, args)
		_, _ = io.Copy(os.Stdout, conn)
	case "-s ready shell cmd activity get-current-user":
		fmt.Println("0")
	default:
		fmt.Println(errors.New("unexpected adb command: " + args))
		os.Exit(1)
	}
	os.Exit(0)
}

func stringsIndex(items []string, want string) int {
	for i, item := range items {
		if item == want {
			return i
		}
	}
	return len(items) - 1
}

func TestDiscoveryMapsNonreadyADBStatesWithoutQueryingThem(t *testing.T) {
	client := adbFixture(t)
	t.Setenv(
		"QUACK_TEST_DEVICES",
		"List of devices attached\noff offline\nlocked unauthorized\npermissions no permissions (user in plugdev group); see [http://developer.android.com/tools/device.html] usb:1-1 transport_id:3\nboot bootloader\nrecover recovery usb:1-2 transport_id:4\nside sideload\nunknown future-status",
	)

	devices, err := client.Discover(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []domain.Device{
		{
			Serial: "off",
			State:  domain.DeviceOffline,
		},
		{
			Serial: "locked",
			State:  domain.DeviceUnauthorized,
		},
		{
			Serial: "permissions",
			State:  domain.DeviceUnavailable,
			Status: "no permissions (user in plugdev group); see [http://developer.android.com/tools/device.html]",
		},
		{
			Serial: "boot",
			State:  domain.DeviceUnavailable,
			Status: "bootloader",
		},
		{
			Serial: "recover",
			State:  domain.DeviceUnavailable,
			Status: "recovery",
		},
		{
			Serial: "side",
			State:  domain.DeviceUnavailable,
			Status: "sideload",
		},
		{
			Serial: "unknown",
			State:  domain.DeviceUnavailable,
			Status: "future-status",
		},
	}, devices)
}

func TestStartupRetriesRejectedSocketAndClosesEachConnection(t *testing.T) {
	client := adbFixture(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	t.Setenv("ANDROID_ADB_SERVER_PORT", port)
	closed := make(chan bool, 2)
	go func() {
		for attempt := range 2 {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			assertADBRequest(t, conn, "host:transport:ready")
			_, _ = io.WriteString(conn, "OKAY")
			assertADBRequest(t, conn, "localabstract:com.example.app.quack.0")
			if attempt == 0 {
				_, _ = io.WriteString(conn, "FAIL000anot ready!")
			} else {
				_, _ = io.WriteString(conn, "OKAY{\"hello\":{\"protocol\":1,\"app\":{\"package\":\"com.example.app\"}}}\n")
				_, err = bufio.NewReader(conn).ReadString('\n')
				assert.NoError(t, err)
				_, _ = io.WriteString(conn, "{\"result\":{\"capabilities\":[]}}\n")
			}
			_, err = conn.Read(make([]byte, 1))
			closed <- errors.Is(err, io.EOF)
			conn.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	description, err := client.Describe(ctx, domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	require.NoError(t, err)
	assert.Empty(t, description.Catalog.All())
	assert.True(t, <-closed)
	assert.True(t, <-closed)
}

func TestOpenUsesFirstLauncherOnSelectedTarget(t *testing.T) {
	client := adbFixture(t)
	t.Setenv("QUACK_TEST_LAUNCHERS", "com.example.app/.Main\ncom.example.app/.Other")
	t.Setenv("QUACK_TEST_OPEN_REPLY", "Status: ok")

	err := client.Open(context.Background(), domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	require.NoError(t, err)
}

func TestOpenReportsMissingLauncher(t *testing.T) {
	client := adbFixture(t)
	t.Setenv("QUACK_TEST_LAUNCHERS", "No activities found")

	err := client.Open(context.Background(), domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	var problem *android.Error
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, "find launcher", problem.Op)
	assert.EqualError(t, problem.Cause, "app has no launcher activity")
}

func TestOpenReportsActivityFailure(t *testing.T) {
	client := adbFixture(t)
	t.Setenv("QUACK_TEST_LAUNCHERS", "com.example.app/.Main")
	t.Setenv("QUACK_TEST_OPEN_REPLY", "Error: activity unavailable")

	err := client.Open(context.Background(), domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	var problem *android.Error
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, "open app", problem.Op)
	assert.EqualError(t, problem.Cause, "Error: activity unavailable")
}

func TestOpenAcceptsComponentNamesContainingFailureWords(t *testing.T) {
	client := adbFixture(t)
	t.Setenv("QUACK_TEST_LAUNCHERS", "com.example.app/.Main")
	t.Setenv("QUACK_TEST_OPEN_REPLY", "Starting: Intent { cmp=com.example.app/.ErrorExceptionActivity }\nStatus: ok")

	err := client.Open(context.Background(), domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	require.NoError(t, err)
}

func TestDescribeReportsWakeFailure(t *testing.T) {
	client := adbFixture(t)
	t.Setenv("QUACK_TEST_WAKE_REPLY", "Broadcasting: Intent { act=com.duckduckgo.quack.WAKE }\n"+
		"Exception occurred while executing 'broadcast':\njava.lang.SecurityException: denied")

	_, err := client.Describe(context.Background(), domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	var problem *android.Error
	require.ErrorAs(t, err, &problem)
	assert.Equal(t, "wake app", problem.Op)
	assert.Contains(t, problem.Cause.Error(), "SecurityException")
}

func TestOpenQuotesNestedLauncherClass(t *testing.T) {
	client := adbFixture(t)
	t.Setenv("QUACK_TEST_LAUNCHERS", "com.example.app/.Main$Inner")
	t.Setenv("QUACK_TEST_OPEN_REPLY", "Status: ok")

	err := client.Open(context.Background(), domain.Target{
		Serial:  "ready",
		Package: "com.example.app",
	})

	require.NoError(t, err)
}
