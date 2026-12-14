package domain

import (
	"encoding/json"
	"fmt"
	"time"
)

// Event is one ordered item of a run's stream. Implementations are Log,
// StepStarted, and StepFinished. Order is the contract: action logs arrive
// between their step's StepStarted and StepFinished.
type Event interface{ event() }

func (Log) event()          {}
func (StepStarted) event()  {}
func (StepFinished) event() {}

// Log is a run message with optional structured data. Nil Data denotes
// absence. A JSON null is present and numeric tokens retain their wire spelling.
// Data is mutable; copying a Log shares its bytes. Producers must supply valid
// JSON and transfer ownership of Data to the recipient.
type Log struct {
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// RunStatus classifies how a run ended.
type RunStatus string

const (
	// RunOK means the capability completed successfully.
	RunOK RunStatus = "ok"
	// RunError means the capability failed or was rejected.
	RunError RunStatus = "error"
	// RunTransportFailed means setup, encoding, or protocol processing failed.
	RunTransportFailed RunStatus = "transport_failed"
	// RunDisconnected means the peer closed or reset the connection.
	RunDisconnected RunStatus = "disconnected"
	// RunCanceled means the caller canceled the run or its deadline expired.
	RunCanceled RunStatus = "canceled"
	// RunDeliveryFailed means an event or outcome could not be delivered.
	RunDeliveryFailed RunStatus = "delivery_failed"
)

// RequestState is the state of the CLI's request to the app's Quack server.
type RequestState string

const (
	// RequestNotSent means the CLI did not attempt to write a request.
	RequestNotSent RequestState = "not_sent"
	// RequestUnanswered means the CLI attempted a request and accepted no terminal
	// reply, so the app may have run the action.
	RequestUnanswered RequestState = "unanswered"
	// RequestAnswered means the app's Quack server sent a valid terminal reply.
	RequestAnswered RequestState = "answered"
)

// Outcome is the terminal state of a run. Request records the request state
// independently of Status. Code retains the capability or runtime error code.
// Cause retains a local failure without encoding it in JSON. Data follows Log's
// presence, number, and ownership rules. Copying an Outcome shares its data bytes.
type Outcome struct {
	Status  RunStatus       `json:"status"`
	Request RequestState    `json:"request"`
	Code    string          `json:"code,omitempty"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
	// Step names the recipe step whose failure escaped the recipe uncaught.
	// Zero means no step failure escaped.
	Step  StepID `json:"step,omitempty"`
	Cause error  `json:"-"`
}

// CommandResult retains a command's exit status and separate untrimmed UTF-8
// output streams. Nonzero status is a completed command, distinct from launch,
// transport, decoding, or cancellation failure.
type CommandResult struct {
	ExitCode int64  `json:"exitCode"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
}

// StepID numbers a recipe step from 1, unique within a run.
type StepID int

// StepKind names the recipe helper a step runs.
type StepKind string

const (
	// StepAction runs an app action.
	StepAction StepKind = "action"
	// StepWait waits for a duration.
	StepWait StepKind = "wait"
	// StepApp opens the target app.
	StepApp StepKind = "app"
	// StepShell runs a device shell command.
	StepShell StepKind = "shell"
	// StepHost runs a host command.
	StepHost StepKind = "host"
)

// StepStatus classifies how a step ended.
type StepStatus string

const (
	// StepOK means the step succeeded.
	StepOK StepStatus = "ok"
	// StepFailed means the step failed. The recipe may still catch the failure.
	StepFailed StepStatus = "failed"
	// StepCanceled means cancellation or output delivery failure stopped the step.
	StepCanceled StepStatus = "canceled"
)

// StepStarted reports that a recipe step began. Label omits the kind prefix,
// for example "app.login user=duck", "5s", "open", or "pm clear app".
type StepStarted struct {
	Step  StepID   `json:"id"`
	Kind  StepKind `json:"kind"`
	Label string   `json:"label"`
}

// StepFinished reports how a started step ended. Message is the action's success
// message or the failure message. Data is the action's result data on success
// and follows Log's presence, number, and ownership rules. Command is set when a
// shell or host command exits nonzero.
type StepFinished struct {
	Step     StepID          `json:"id"`
	Status   StepStatus      `json:"status"`
	Duration time.Duration   `json:"-"`
	Code     string          `json:"code,omitempty"`
	Message  string          `json:"message,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
	Command  *CommandResult  `json:"command,omitempty"`
}

// ShortDuration formats d for people: "340ms" under a second, "1.2s" or "5s"
// under a minute, and "1m05s" from a minute.
func ShortDuration(d time.Duration) string {
	if milliseconds := d.Round(time.Millisecond); milliseconds < time.Second {
		return fmt.Sprintf("%dms", milliseconds.Milliseconds())
	}
	if tenths := d.Round(100 * time.Millisecond); tenths < time.Minute {
		if tenths%time.Second == 0 {
			return fmt.Sprintf("%ds", tenths/time.Second)
		}
		return fmt.Sprintf("%.1fs", tenths.Seconds())
	}
	seconds := int64(d.Round(time.Second) / time.Second)
	return fmt.Sprintf("%dm%02ds", seconds/60, seconds%60)
}
