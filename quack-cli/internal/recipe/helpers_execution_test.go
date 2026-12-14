package recipe_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHelpersUsePreparedFactsAndMaskOnlyCommandPresentation(t *testing.T) {
	environment := map[string]string{"TOKEN": "secret-value", "ANDROID_SERIAL": "host-value"}
	app, prepared, cwd := preparedHelpers(t, `import q from 'quack'
 q.recipe({id:'entry',run(){
  const secret=q.env.TOKEN
  q.log('authored '+secret,{id:9223372036854775807n})
  const output=q.host.exec('printf '+secret)
  const location=q.host.exec('pwd')
  const serial=q.host.exec('printf "$ANDROID_SERIAL"')
  return {output,location:location.trim(),serial,original:q.env.ANDROID_SERIAL,device:q.device.serial,app:q.app.package,missing:q.env.MISSING===undefined}
 }})`, environment, nil)
	environment["TOKEN"] = "changed-after-preparation"
	var events []domain.Event

	outcome, err := app.Run(context.Background(), prepared, recordEvents(&events))

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	expected, _ := json.Marshal(map[string]any{
		"output":   "secret-value",
		"location": cwd,
		"serial":   "device",
		"original": "host-value",
		"device":   "device",
		"app":      "app",
		"missing":  true,
	})
	assertRecipeData(t, string(expected), outcome.Data)
	require.Len(t, events, 7)
	log := events[0].(domain.Log)
	assert.Equal(t, "authored secret-value", log.Message)
	assertRecipeData(t, `{"id":9223372036854775807}`, log.Data)
	assert.Equal(t, []domain.Event{
		domain.StepStarted{Step: 1, Kind: domain.StepHost, Label: "printf ***"},
		domain.StepFinished{Step: 1, Status: domain.StepOK},
		domain.StepStarted{Step: 2, Kind: domain.StepHost, Label: "pwd"},
		domain.StepFinished{Step: 2, Status: domain.StepOK},
		domain.StepStarted{Step: 3, Kind: domain.StepHost, Label: `printf "$ANDROID_SERIAL"`},
		domain.StepFinished{Step: 3, Status: domain.StepOK},
	}, events[1:])
}

func TestHostAndDeviceCommandFailuresRetainOutput(t *testing.T) {
	platform := helperPlatform{shell: func(ctx context.Context, target domain.Target, text string) (domain.CommandResult, error) {
		assert.Equal(t, domain.Target{Serial: "device", Package: "app"}, target)
		assert.Equal(t, "literal ${NAME}", text)
		return domain.CommandResult{ExitCode: 7, Stdout: "device out", Stderr: "device err"}, nil
	}}
	app, prepared, _ := preparedHelpers(t, `import q from 'quack';q.recipe({id:'entry',run(){
  const errors=[]
  try{q.host.exec('printf out; printf err >&2; exit 9')}catch(e){errors.push({code:e.code,exitCode:e.exitCode,stdout:e.stdout,stderr:e.stderr})}
  try{q.device.shell('literal ${NAME}')}catch(e){errors.push({code:e.code,...e.data})}
  return errors
 }})`, nil, platform)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assertRecipeData(
		t,
		`[{"code":"command_failed","exitCode":9,"stdout":"out","stderr":"err"},{"code":"command_failed","exitCode":7,"stdout":"device out","stderr":"device err"}]`,
		outcome.Data,
	)
}

func TestStructuredLogsPreserveAbsentAndNullAndConsole(t *testing.T) {
	app, prepared := preparedRecipe(
		t,
		`import q from 'quack';q.recipe({id:'entry',run(){q.log('absent');q.log('null',null);console.log('hello',1,2n)}})`,
		nil,
	)
	var logs []domain.Log

	outcome, err := app.Run(context.Background(), prepared, func(event domain.Event) error {
		if log, ok := event.(domain.Log); ok {
			logs = append(logs, log)
		}
		return nil
	})

	require.NoError(t, err)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assert.Equal(t, []domain.Log{{Message: "absent"}, {Message: "null", Data: json.RawMessage("null")}, {Message: "hello 1 2"}}, logs)
	assert.Empty(t, outcome.Data)
}

func TestAuthoredQuackErrorRetainsCodeAndExactData(t *testing.T) {
	app, prepared := preparedRecipe(
		t,
		`import q from 'quack';q.recipe({id:'entry',run(){throw new q.QuackError('controlled',{code:'example',data:{id:123456789012345678901234567890n}})}})`,
		nil,
	)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.RunError, outcome.Status)
	assert.Equal(t, "example", outcome.Code)
	assert.Equal(t, "controlled", outcome.Message)
	assertRecipeData(t, `{"id":123456789012345678901234567890}`, outcome.Data)
}

func TestWaitCancellationCannotBeCaughtToStartCommand(t *testing.T) {
	app, prepared, cwd := preparedHelpers(
		t,
		`import q from 'quack';q.recipe({id:'entry',run(){q.log('waiting');try{q.wait('1h')}catch{}q.host.exec('touch forbidden')}})`,
		nil,
		nil,
	)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	outcome, err := app.Run(ctx, prepared, func(event domain.Event) error {
		if log, ok := event.(domain.Log); ok && log.Message == "waiting" {
			cancel()
		}
		return nil
	})

	require.NoError(t, err)
	assert.Equal(t, domain.RunCanceled, outcome.Status)
	_, err = os.Stat(filepath.Join(cwd, "forbidden"))
	assert.True(t, os.IsNotExist(err))
}

func TestHostCommandCancellationReapsDescendants(t *testing.T) {
	app, prepared, cwd := preparedHelpers(
		t,
		`import q from 'quack';q.recipe({id:'entry',run(){q.host.exec('echo ready > started; sleep 60 & wait')}})`,
		nil,
		nil,
	)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan domain.Outcome, 1)
	go func() { outcome, _ := app.Run(ctx, prepared, nil); done <- outcome }()
	deadline := time.After(5 * time.Second)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	waiting := true
	for waiting {
		select {
		case <-ticker.C:
			if _, err := os.Stat(filepath.Join(cwd, "started")); err == nil {
				waiting = false
			}
		case <-deadline:
			t.Fatal("command did not start")
		}
	}
	cancel()

	select {
	case outcome := <-done:
		assert.Equal(t, domain.RunCanceled, outcome.Status)
	case <-time.After(5 * time.Second):
		t.Fatal("command descendants blocked cancellation")
	}
}

func TestAppOpenFailureIsRecoverableAndTargetIsSelected(t *testing.T) {
	opened := false
	platform := helperPlatform{open: func(ctx context.Context, target domain.Target) error {
		opened = true
		assert.Equal(t, domain.Target{Serial: "device", Package: "app"}, target)
		return errors.New("cannot open")
	}}
	app, prepared, _ := preparedHelpers(
		t,
		`import q from 'quack';q.recipe({id:'entry',run(){try{q.app.open()}catch(e){return {code:e.code,message:e.message}}}})`,
		nil,
		platform,
	)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	assert.True(t, opened)
	require.Equal(t, domain.RunOK, outcome.Status, outcome.Message)
	assertRecipeData(t, `{"code":"open_app_failed","message":"cannot open"}`, outcome.Data)
}

func TestFailHelperRetainsControlledOutcome(t *testing.T) {
	app, prepared := preparedRecipe(t, `import q from 'quack';q.recipe({id:'entry',run(){q.fail('stop',{code:'stopped',data:42n})}})`, nil)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.RunError, outcome.Status)
	assert.Equal(t, "stopped", outcome.Code)
	assert.Equal(t, "stop", outcome.Message)
	assertRecipeData(t, "42", outcome.Data)
}

func TestHostCommandRejectsInvalidUTF8(t *testing.T) {
	app, prepared := preparedRecipe(t, `import q from 'quack';q.recipe({id:'entry',run(){q.host.exec("printf '\\377'")}})`, nil)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.RunError, outcome.Status)
	assert.Equal(t, "host_failed", outcome.Code)
	assert.True(t, strings.Contains(outcome.Message, "UTF-8"), outcome.Message)
}

func TestHelperTextRejectsInvalidUnicodeBeforeSideEffects(t *testing.T) {
	for _, body := range []string{`q.log('\ud800')`, `q.host.exec('printf "\ud800"')`, `q.device.shell('\ud800')`, `q.fail('\ud800')`} {
		t.Run(body, func(t *testing.T) {
			app, prepared := preparedRecipe(t, "import q from 'quack';q.recipe({id:'entry',run(){"+body+"}})", nil)

			outcome, err := app.Run(context.Background(), prepared, nil)

			require.NoError(t, err)
			assert.Equal(t, domain.RunError, outcome.Status)
			assert.Contains(t, outcome.Message, "Unicode")
		})
	}
}

func TestEnvironmentReadRejectsInvalidUTF8(t *testing.T) {
	app, prepared := preparedRecipe(
		t,
		`import q from 'quack';q.recipe({id:'entry',run(){return q.env.INVALID}})`,
		map[string]string{"INVALID": string([]byte{0xff})},
	)

	outcome, err := app.Run(context.Background(), prepared, nil)

	require.NoError(t, err)
	assert.Equal(t, domain.RunError, outcome.Status)
	assert.Equal(t, "env_failed", outcome.Code)
}
