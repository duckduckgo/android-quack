package tui

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type actionExecutor func(
	ctx context.Context,
	invocation domain.PreparedInvocation,
	onLog func(log domain.Log) error,
) (domain.Outcome, *runner.ExecutionFailure)

func (f actionExecutor) Execute(
	ctx context.Context,
	invocation domain.PreparedInvocation,
	onLog func(log domain.Log) error,
) (domain.Outcome, *runner.ExecutionFailure) {
	return f(ctx, invocation, onLog)
}

func startAction(t *testing.T, executor actionExecutor) (*model, <-chan struct{}, tea.Cmd) {
	t.Helper()
	m := browser(t, capability(t, domain.ActionKind), nil)
	m.app.Executor = executor
	prepare := m.prepare()
	m.Update(prepare())
	require.True(t, m.prepared.Valid())
	batch := m.startActivity()().(tea.BatchMsg)
	done := make(chan struct{})
	go func() { defer close(done); batch[0]() }()
	t.Cleanup(func() {
		m.invalidate()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("run did not release its resources")
		}
	})
	return m, done, batch[1]
}

func TestActivityStreamsLogsBeforeOutcome(t *testing.T) {
	data := json.RawMessage(`{"long":9223372036854775807,"precise":1.234567890123456789}`)
	m, done, next := startAction(t, func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		if err := onLog(domain.Log{Message: "first", Data: data}); err != nil {
			panic(err)
		}
		return domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered, Message: "complete", Data: data}, nil
	})
	m.preferences.ShowData = true

	_, next = m.Update(next())
	first := m.View().Content
	_, next = m.Update(next())
	<-done

	assert.Contains(t, first, "first")
	assert.NotContains(t, first, "complete")
	assert.Equal(
		t,
		&domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered, Message: "complete", Data: data},
		m.activity.outcome,
	)
	assert.False(t, m.busy)
	assert.Nil(t, next)
	assert.Contains(t, m.View().Content, `9223372036854775807`)
}

func TestActivityCancellationWaitsForExecutorCleanup(t *testing.T) {
	released := make(chan struct{})
	m, done, next := startAction(t, func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		if err := onLog(domain.Log{Message: "entered"}); err != nil {
			panic(err)
		}
		<-ctx.Done()
		close(released)
		return domain.Outcome{}, &runner.ExecutionFailure{Cause: ctx.Err(), Request: domain.RequestUnanswered}
	})
	_, next = m.Update(next())

	m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m.Update(next())
	<-done

	assert.Equal(t, domain.RunCanceled, m.activity.outcome.Status)
	assert.Equal(t, domain.RequestUnanswered, m.activity.outcome.Request)
	assert.False(t, m.busy)
	select {
	case <-released:
	default:
		t.Fatal("outcome arrived before cleanup")
	}
}

func TestSessionExitReleasesBlockedLogDelivery(t *testing.T) {
	entered := make(chan struct{})
	m, done, next := startAction(t, func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		close(entered)
		for {
			if err := onLog(domain.Log{Message: "stream"}); err != nil {
				return domain.Outcome{}, &runner.ExecutionFailure{Cause: err, Request: domain.RequestUnanswered}
			}
		}
	})
	<-entered
	stale := next()

	m.invalidate()
	m.Update(stale)
	<-done

	assert.Equal(t, browseScreen, m.screen)
	assert.Nil(t, m.activity)
	assert.False(t, m.busy)
	assert.False(t, m.prepared.Valid())
}

func TestTargetChangeCancelsActiveRun(t *testing.T) {
	m, done, next := startAction(t, func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		if err := onLog(domain.Log{Message: "entered"}); err != nil {
			panic(err)
		}
		<-ctx.Done()
		return domain.Outcome{}, &runner.ExecutionFailure{Cause: ctx.Err(), Request: domain.RequestUnanswered}
	})
	_, next = m.Update(next())
	target := domain.Target{Serial: "device-2", Package: "com.example.other"}

	m.describe(target)
	m.Update(next())
	<-done

	assert.Equal(t, target, m.target)
	assert.Equal(t, browseScreen, m.screen)
	assert.Nil(t, m.activity)
	assert.False(t, m.prepared.Valid())
}

func TestDeviceLossCancelsRunAndInvalidatesCatalog(t *testing.T) {
	m, done, next := startAction(t, func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		if err := onLog(domain.Log{Message: "entered"}); err != nil {
			panic(err)
		}
		<-ctx.Done()
		return domain.Outcome{}, &runner.ExecutionFailure{Cause: ctx.Err(), Request: domain.RequestUnanswered}
	})
	_, next = m.Update(next())

	m.applyDevices(trackedDevices{target: m.target, devices: []domain.Device{{Serial: m.target.Serial, State: domain.DeviceOffline}}})
	m.Update(next())
	<-done

	assert.Equal(t, domain.RunCanceled, m.activity.outcome.Status)
	assert.Empty(t, m.catalog.All())
	assert.False(t, m.prepared.Valid())
	assert.Contains(t, m.message, "Target unavailable")
}

func TestDisconnectedOutcomeRemainsInspectable(t *testing.T) {
	m, done, next := startAction(t, func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		return domain.Outcome{}, &runner.ExecutionFailure{
			Cause:        errors.New("peer closed"),
			Disconnected: true,
			Request:      domain.RequestUnanswered,
		}
	})

	m.Update(next())
	<-done

	assert.Equal(t, domain.RunDisconnected, m.activity.outcome.Status)
	assert.False(t, m.busy)
	assert.Contains(t, m.View().Content, "peer closed")
}

func TestDeviceTrackingRefreshesPickerAndIgnoresOldTarget(t *testing.T) {
	m := browser(t, capability(t, domain.ActionKind), nil)
	m.target = domain.Target{}
	m.screen = targetsScreen
	devices := []domain.Device{{Serial: "new", State: domain.DeviceReady, Packages: []string{"app"}}}

	m.applyDevices(trackedDevices{devices: devices})
	m.applyDevices(trackedDevices{target: domain.Target{Serial: "old", Package: "app"}})

	assert.Contains(t, ansi.Strip(m.View().Content), "▸ new")
	assert.Equal(t, devices, m.devices)
}

type trackingCatalog struct {
	catalogClient
	entered chan struct{}
}

func (c trackingCatalog) Discover(ctx context.Context) ([]domain.Device, error) {
	close(c.entered)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestSessionCancellationReleasesDeviceTracking(t *testing.T) {
	m := browser(t, capability(t, domain.ActionKind), nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.ctx = ctx
	entered := make(chan struct{})
	m.app.Catalog = trackingCatalog{entered: entered}
	track := m.track()
	finished := make(chan tea.Msg, 1)
	go func() { finished <- track() }()
	<-entered

	m.target = domain.Target{Serial: "new-device", Package: "app"}
	m.View()
	cancel()
	var result tea.Msg
	select {
	case result = <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("device tracking did not stop")
	}
	m.Update(result)

	assert.Equal(t, domain.Target{Serial: "new-device", Package: "app"}, m.target)
	assert.Empty(t, m.trackingGate)
	assert.Empty(t, m.message)
}

func TestQuittingCompletedActivityCanRenderBeforeQuitCommand(t *testing.T) {
	m, done, next := startAction(t, func(
		ctx context.Context,
		invocation domain.PreparedInvocation,
		onLog func(log domain.Log) error,
	) (domain.Outcome, *runner.ExecutionFailure) {
		return domain.Outcome{Status: domain.RunOK, Request: domain.RequestAnswered}, nil
	})
	m.Update(next())
	<-done

	m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	_, quit := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

	require.NotNil(t, quit)
	assert.NotPanics(t, func() { m.View() })
}

func TestReselectingSameTargetIgnoresEarlierDeviceSnapshot(t *testing.T) {
	m := browser(t, capability(t, domain.ActionKind), nil)
	old := trackedDevices{target: m.target, targetVersion: m.targetVersion}

	m.describe(m.target)
	m.applyDevices(old)

	assert.True(t, m.busy)
	assert.Empty(t, m.message)
}
