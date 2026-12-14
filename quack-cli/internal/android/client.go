// Package android discovers Android apps and translates their advertised actions
// into domain catalogs. It executes actions on their prepared targets.
package android

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/protocol"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
)

// Client uses the ADB executable at ADB, or "adb" from PATH when ADB is empty.
// Calls share no connection state and may run concurrently. Describe, Execute,
// and Shell connect directly to the local ADB server, using
// ANDROID_ADB_SERVER_PORT or port 5037. ADB_SERVER_SOCKET is unsupported and must
// be empty. Connection settings are read from the process environment for each
// connection.
type Client struct {
	ADB string
}

// Error identifies an Android boundary failure. Op names the failed operation;
// Target identifies the selected app when available. Unwrap retains the cause.
type Error struct {
	Op     string
	Target domain.Target
	Cause  error
}

// Error describes the failed operation and its cause.
func (e *Error) Error() string {
	return fmt.Sprintf("android %s [%s %s]: %v", e.Op, e.Target.Serial, e.Target.Package, e.Cause)
}

// Unwrap returns the underlying failure, including context cancellation.
func (e *Error) Unwrap() error {
	return e.Cause
}

func (c Client) command(ctx context.Context, args ...string) (string, error) {
	executable := c.ADB
	if executable == "" {
		executable = "adb"
	}
	output, err := exec.CommandContext(ctx, executable, args...).CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		command := "adb " + strings.Join(args, " ")
		if detail := strings.TrimSpace(string(output)); detail != "" {
			return "", fmt.Errorf("%s: %w: %s", command, err, detail)
		}
		return "", fmt.Errorf("%s: %w", command, err)
	}
	return strings.TrimSpace(string(output)), nil
}

// Discover lists connected devices, including unavailable states, and queries
// ready devices for their model and Quack receiver packages concurrently. ADB
// device, offline, and unauthorized states become DeviceReady, DeviceOffline, and
// DeviceUnauthorized. All other states, such as recovery or "no permissions
// (...)", become DeviceUnavailable with the ADB state text as Status and are not
// queried for model or apps. A ready device whose query fails becomes
// DeviceUnavailable with its Problem set, so one faulty device does not hide the
// others. A failed device listing returns an Error whose cause is a
// domain.TargetError coded AdbMissing when the ADB executable does not exist and
// AdbFailed otherwise. Cancellation returns an Error wrapping the context error.
// Returned collections belong to the caller.
func (c Client) Discover(ctx context.Context) ([]domain.Device, error) {
	output, err := c.command(ctx, "devices", "-l")
	var devices []domain.Device
	if err == nil {
		devices, err = parseDevices(output)
	}
	if err != nil {
		return nil, &Error{
			Op:    "discover devices",
			Cause: listingProblem(err),
		}
	}
	var queries sync.WaitGroup
	for i := range devices {
		d := &devices[i]
		if d.State != domain.DeviceReady {
			continue
		}
		queries.Go(func() {
			if err := c.queryDevice(ctx, d); err != nil {
				*d = domain.Device{
					Serial:  d.Serial,
					State:   domain.DeviceUnavailable,
					Problem: err.Error(),
				}
			}
		})
	}
	queries.Wait()
	if err := ctx.Err(); err != nil {
		return nil, &Error{
			Op:    "discover devices",
			Cause: err,
		}
	}
	return devices, nil
}

// listingProblem translates a failed device listing into a domain fact.
// Cancellation stays a context error.
func listingProblem(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	code := domain.AdbFailed
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		code = domain.AdbMissing
	}
	return &domain.TargetError{Code: code, Cause: err}
}

// queryDevice fills the model and Quack receiver packages of a ready device.
func (c Client) queryDevice(ctx context.Context, d *domain.Device) error {
	target := domain.Target{Serial: d.Serial}
	model, err := c.command(ctx, "-s", d.Serial, "shell", "getprop ro.product.model")
	if err != nil {
		return &Error{Op: "read model", Target: target, Cause: err}
	}
	output, err := c.command(
		ctx,
		"-s",
		d.Serial,
		"shell",
		"cmd package query-receivers --components --user current -a com.duckduckgo.quack.WAKE",
	)
	var packages []string
	if err == nil {
		packages, err = parsePackages(output)
	}
	if err != nil {
		return &Error{Op: "discover apps", Target: target, Cause: err}
	}
	d.Model = model
	d.Packages = packages
	return nil
}

func parseDevices(output string) ([]domain.Device, error) {
	var devices []domain.Device
	header := false
	seen := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "* daemon ") {
			continue
		}
		if line == "List of devices attached" {
			header = true
			continue
		}
		fields := strings.Fields(line)
		if !header || len(fields) < 2 || !validSerial(fields[0]) || seen[fields[0]] {
			return nil, fmt.Errorf("malformed adb device listing: %q", line)
		}
		device := domain.Device{Serial: fields[0]}
		switch status := deviceStatus(fields[1:]); status {
		case "device":
			device.State = domain.DeviceReady
		case "offline":
			device.State = domain.DeviceOffline
		case "unauthorized":
			device.State = domain.DeviceUnauthorized
		default:
			device.State = domain.DeviceUnavailable
			device.Status = status
		}
		devices = append(devices, device)
		seen[fields[0]] = true
	}
	if !header {
		return nil, errors.New("adb did not return a device listing")
	}
	return devices, nil
}

var deviceProperty = regexp.MustCompile(`^[a-z_]+:`)

// deviceStatus joins the state words of an adb device line, which can span
// several fields as in "no permissions (...)", up to the first key:value
// property such as usb:1-1.
func deviceStatus(fields []string) string {
	end := slices.IndexFunc(fields, deviceProperty.MatchString)
	if end < 0 {
		end = len(fields)
	}
	return strings.Join(fields[:end], " ")
}

var activityName = regexp.MustCompile(`^[A-Za-z_.$][A-Za-z0-9_.$]*$`)

var packageName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

func validSerial(serial string) bool {
	return serial != "" && !strings.HasPrefix(serial, "-") && !strings.ContainsAny(serial, " \t\n\r\x00")
}

func parsePackages(output string) ([]string, error) {
	packages := []string{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == "No receivers found" {
			continue
		}
		pkg, component, ok := strings.Cut(line, "/")
		if !ok || !packageName.MatchString(pkg) || component == "" {
			return nil, fmt.Errorf("malformed Quack receiver: %q", line)
		}
		if !slices.Contains(packages, pkg) {
			packages = append(packages, pkg)
		}
	}
	return packages, nil
}

// Describe wakes an app through its Quack receiver, checks its protocol and
// package, and returns its validated catalog and advertised app version. The
// background wake includes stopped apps. Wake, connection, and hello share a
// ten-second budget bounded by ctx. Rejected app sockets retry every 50 ms within
// that budget; negotiation and protocol failures do not retry. After the hello,
// ctx controls the exchange and must bound unresponsive peers.
//
// Describe owns each attempted connection to the ADB server and closes it
// before returning on success, failure, or cancellation. It creates no
// persistent ADB forward.
func (c Client) Describe(ctx context.Context, target domain.Target) (description runner.Description, err error) {
	err = c.withApp(ctx, target, func(conn net.Conn, reader *bufio.Reader, appVersion string) error {
		failed := func(op string, err error) error {
			return &Error{
				Op:     op,
				Target: target,
				Cause:  err,
			}
		}
		if _, err = conn.Write(protocol.DescribeRequest()); err != nil {
			return failed("request catalog", err)
		}
		frame, err := protocol.ReadFrame(reader)
		if err != nil {
			return failed("read catalog", err)
		}
		catalog, err := protocol.DecodeCatalog(frame, target.Package)
		if err != nil {
			return failed("translate catalog", err)
		}
		description = runner.Description{Catalog: catalog, AppVersion: appVersion}
		return nil
	})
	if err != nil {
		return runner.Description{}, err
	}
	return description, nil
}

// Execute exchanges a prepared action with its Android target. It encodes with
// protocol.RunRequest before I/O and owns the connection and cancellation watcher.
// All local resources are released before it returns. Closing the
// connection requests cooperative remote cancellation without confirming cleanup
// or reversing side effects. Startup follows Describe. The action request is
// never retried.
//
// Logs call onLog inline in wire order. A nil callback discards logs. A callback
// error stops the exchange and remains available through the failure cause,
// unless ctx is also canceled. The caller must unblock its own callback on
// cancellation. Success returns the app outcome and a nil failure. Local failures
// return a zero outcome and execution observations. Call runner.Runner.Run to
// apply cancellation, delivery-failure, and terminal outcome policy.
func (c Client) Execute(
	ctx context.Context,
	invocation domain.PreparedInvocation,
	onLog func(log domain.Log) error,
) (domain.Outcome, *runner.ExecutionFailure) {
	target := invocation.Target()
	request := domain.RequestNotSent
	failed := func(cause error) (domain.Outcome, *runner.ExecutionFailure) {
		disconnected := errors.Is(cause, io.EOF) || errors.Is(cause, io.ErrUnexpectedEOF) || errors.Is(cause, syscall.ECONNRESET) ||
			errors.Is(cause, syscall.EPIPE)
		return domain.Outcome{}, &runner.ExecutionFailure{
			Cause:        cause,
			Request:      request,
			Disconnected: disconnected,
		}
	}
	payload, err := protocol.RunRequest(invocation)
	if err != nil {
		return failed(&Error{
			Op:     "encode action",
			Target: target,
			Cause:  err,
		})
	}
	var outcome domain.Outcome
	err = c.withApp(ctx, target, func(conn net.Conn, reader *bufio.Reader, appVersion string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		// A failed write can still reach the app, so record uncertainty before sending.
		request = domain.RequestUnanswered
		if _, err := conn.Write(payload); err != nil {
			return &Error{
				Op:     "send action",
				Target: target,
				Cause:  err,
			}
		}
		reply, err := protocol.ReadReply(ctx, reader, onLog)
		if err != nil {
			return &Error{
				Op:     "read action reply",
				Target: target,
				Cause:  err,
			}
		}
		outcome = reply
		return nil
	})
	if err != nil {
		return failed(err)
	}
	return outcome, nil
}

// Open launches the selected app's first launcher activity in the foreground.
// Apps without a launcher fail explicitly. A successful return confirms Android
// accepted the activity start; it does not imply that the Quack server is ready.
// The caller owns ctx. Cancellation terminates the local ADB command; completed
// Android side effects are not reversed.
func (c Client) Open(ctx context.Context, target domain.Target) error {
	if !validSerial(target.Serial) || !packageName.MatchString(target.Package) {
		return &Error{
			Op:     "validate target",
			Target: target,
			Cause:  errors.New("a device serial and Android package name are required"),
		}
	}
	output, err := c.command(
		ctx,
		"-s",
		target.Serial,
		"shell",
		"cmd package query-activities --components --user current -a android.intent.action.MAIN -c android.intent.category.LAUNCHER "+
			target.Package,
	)
	if err != nil {
		return &Error{
			Op:     "find launcher",
			Target: target,
			Cause:  err,
		}
	}
	component := ""
	for _, line := range strings.Split(output, "\n") {
		candidate := strings.TrimSpace(line)
		pkg, activity, ok := strings.Cut(candidate, "/")
		if ok && pkg == target.Package && activity != "" && activityName.MatchString(activity) {
			component = candidate
			break
		}
	}
	if component == "" {
		return &Error{
			Op:     "find launcher",
			Target: target,
			Cause:  errors.New("app has no launcher activity"),
		}
	}
	output, err = c.command(ctx, "-s", target.Serial, "shell", "am start -W --user current -n '"+component+"'")
	if err == nil {
		err = activityManagerFailure(output)
	}
	if err != nil {
		return &Error{
			Op:     "open app",
			Target: target,
			Cause:  err,
		}
	}
	return nil
}

// activityManagerFailure reports output in which am announced a failure. Output
// echoes the intent, and a package or component name may contain words such as
// "Error", so only lines that begin with a failure marker count.
func activityManagerFailure(output string) error {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		for _, marker := range []string{"Error", "Exception", "Security exception", "java."} {
			if strings.HasPrefix(line, marker) {
				return errors.New(output)
			}
		}
	}
	return nil
}

// withApp wakes and connects to the target's Quack server, completes the hello
// within the startup budget, and runs exchange while a watchdog keeps the app
// in the foreground. It closes the connection before returning.
func (c Client) withApp(
	ctx context.Context,
	target domain.Target,
	exchange func(conn net.Conn, reader *bufio.Reader, appVersion string) error,
) error {
	fail := func(op string, cause error) error {
		return &Error{
			Op:     op,
			Target: target,
			Cause:  cause,
		}
	}
	if !validSerial(target.Serial) || !packageName.MatchString(target.Package) {
		return fail("validate target", errors.New("a device serial and Android package name are required"))
	}
	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	user, err := c.wakeApp(startup, target)
	if err != nil {
		return err
	}
	conn, err := connectWithRetry(startup, target, target.Package+".quack."+user)
	if err != nil {
		return err
	}
	defer conn.Close()
	canceled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(canceled)
		conn.Close()
	})
	defer func() {
		if !stop() {
			<-canceled
		}
	}()
	reader := bufio.NewReader(conn)
	appVersion, err := awaitHello(ctx, startup, conn, reader, target)
	if err != nil {
		return err
	}
	cancel()
	if err := ctx.Err(); err != nil {
		return fail("communicate with app", err)
	}
	defer c.startWatchdog(ctx, target)()
	err = exchange(conn, reader, appVersion)
	if err != nil && ctx.Err() != nil {
		return fail("communicate with app", ctx.Err())
	}
	return err
}

// wakeApp broadcasts the Quack wake intent, including stopped packages so a
// force-stopped app can start without opening UI, and returns the current
// Android user ID.
func (c Client) wakeApp(ctx context.Context, target domain.Target) (string, error) {
	fail := func(op string, cause error) (string, error) {
		return "", &Error{Op: op, Target: target, Cause: cause}
	}
	wake, err := c.command(
		ctx,
		"-s",
		target.Serial,
		"shell",
		"am broadcast -a com.duckduckgo.quack.WAKE -p "+target.Package+" --include-stopped-packages",
	)
	if err != nil {
		return fail("wake app", err)
	}
	if err := activityManagerFailure(wake); err != nil {
		return fail("wake app", err)
	}
	user, err := c.command(ctx, "-s", target.Serial, "shell", "cmd activity get-current-user")
	if err != nil {
		return fail("read current user", err)
	}
	if _, err = strconv.ParseUint(user, 10, 32); err != nil {
		return fail("read current user", errors.New("adb returned an invalid user id"))
	}
	return user, nil
}

// connectWithRetry connects to the app's abstract socket through the ADB
// server. Sockets the app has not opened yet are retried every 50 ms until ctx
// ends; other failures return immediately.
func connectWithRetry(ctx context.Context, target domain.Target, socket string) (net.Conn, error) {
	fail := func(op string, cause error) (net.Conn, error) {
		return nil, &Error{Op: op, Target: target, Cause: cause}
	}
	address, err := adbServerAddress()
	if err != nil {
		return fail("configure ADB server", err)
	}
	for {
		conn, err := connectApp(ctx, address, target.Serial, socket)
		if err == nil {
			return conn, nil
		}
		var problem *Error
		var rejected *serviceRejection
		if !errors.As(err, &problem) || problem.Op != "connect app" || !errors.As(err, &rejected) {
			if problem != nil {
				problem.Target = target
				return nil, problem
			}
			return fail("connect ADB server", err)
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fail("wait for app startup", ctx.Err())
		case <-timer.C:
		}
	}
}

// awaitHello reads and validates the server hello before the startup deadline,
// which also bounds a server that connects but never says hello. It returns
// the advertised app version and clears the deadline for the exchange.
func awaitHello(
	ctx context.Context,
	startup context.Context,
	conn net.Conn,
	reader *bufio.Reader,
	target domain.Target,
) (string, error) {
	fail := func(op string, cause error) (string, error) {
		return "", &Error{Op: op, Target: target, Cause: cause}
	}
	deadline, _ := startup.Deadline()
	if err := conn.SetReadDeadline(deadline); err != nil {
		return fail("set startup deadline", err)
	}
	hello, err := protocol.ReadFrame(reader)
	var appVersion string
	if err == nil {
		appVersion, err = protocol.DecodeHello(hello, target.Package)
	}
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return fail("negotiate protocol", err)
	}
	if err := conn.SetReadDeadline(time.Time{}); err != nil {
		return fail("clear startup deadline", err)
	}
	return appVersion, nil
}

// startWatchdog starts the Quack foreground service if the exchange outlasts
// three seconds, so Android keeps the app alive. Keeping the app alive is best
// effort; the app's reply still decides the outcome. The returned function stops
// the watchdog and waits for it to finish.
func (c Client) startWatchdog(ctx context.Context, target domain.Target) func() {
	watchdog, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		select {
		case <-watchdog.Done():
			return
		case <-timer.C:
		}
		_, _ = c.command(
			watchdog,
			"-s",
			target.Serial,
			"shell",
			"am start-foreground-service -n "+target.Package+"/com.duckduckgo.quack.android.QuackService",
		)
	}()
	return func() {
		stop()
		<-done
	}
}

func connectApp(ctx context.Context, address string, serial string, socket string) (net.Conn, error) {
	return connectService(ctx, address, serial, "localabstract:"+socket, "connect app")
}

func connectService(ctx context.Context, address string, serial string, service string, operation string) (net.Conn, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	canceled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(canceled)
		conn.Close()
	})
	defer func() {
		if !stop() {
			<-canceled
		}
	}()
	fail := func(op string, cause error) (net.Conn, error) {
		conn.Close()
		if ctx.Err() != nil {
			cause = ctx.Err()
		}
		return nil, &Error{
			Op:    op,
			Cause: cause,
		}
	}
	if err = adbRequest(conn, "host:transport:"+serial); err != nil {
		return fail("select ADB transport", err)
	}
	if err = adbRequest(conn, service); err != nil {
		return fail(operation, err)
	}
	if err := ctx.Err(); err != nil {
		return fail(operation, err)
	}
	return conn, nil
}

type serviceRejection struct {
	message string
}

func (e *serviceRejection) Error() string {
	return "ADB rejected service: " + e.message
}

func adbServerAddress() (string, error) {
	if os.Getenv("ADB_SERVER_SOCKET") != "" {
		return "", errors.New("ADB_SERVER_SOCKET is unsupported; unset it and use a local ADB server with ANDROID_ADB_SERVER_PORT")
	}
	port := os.Getenv("ANDROID_ADB_SERVER_PORT")
	if port == "" {
		port = "5037"
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 {
		return "", errors.New("ANDROID_ADB_SERVER_PORT must be a port number between 1 and 65535")
	}
	return net.JoinHostPort("127.0.0.1", port), nil
}

func adbRequest(conn net.Conn, service string) error {
	if len(service) > 0xffff {
		return errors.New("ADB service request exceeds 65535 bytes")
	}
	if _, err := io.WriteString(conn, fmt.Sprintf("%04x%s", len(service), service)); err != nil {
		return err
	}
	var status [4]byte
	if _, err := io.ReadFull(conn, status[:]); err != nil {
		return fmt.Errorf("read ADB status: %w", err)
	}
	switch string(status[:]) {
	case "OKAY":
		return nil
	case "FAIL":
		var size [4]byte
		if _, err := io.ReadFull(conn, size[:]); err != nil {
			return fmt.Errorf("read ADB failure length: %w", err)
		}
		length, err := strconv.ParseUint(string(size[:]), 16, 16)
		if err != nil {
			return fmt.Errorf("invalid ADB failure length %q", size)
		}
		message := make([]byte, int(length))
		if _, err := io.ReadFull(conn, message); err != nil {
			return fmt.Errorf("read ADB failure: %w", err)
		}
		return &serviceRejection{
			message: string(message),
		}
	default:
		return fmt.Errorf("invalid ADB status %q", status)
	}
}
