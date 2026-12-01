package domain

import "encoding/json"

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
	// RunDeliveryFailed means a log or outcome could not be delivered.
	RunDeliveryFailed RunStatus = "delivery_failed"
)

// RemoteState describes what the host knows about remote execution.
type RemoteState string

const (
	// RemoteNotSent means no action request write was attempted.
	RemoteNotSent RemoteState = "not_sent"
	// RemoteUnknown means an attempted request has no accepted terminal reply.
	RemoteUnknown RemoteState = "unknown"
	// RemoteReplied means the app supplied a valid terminal reply.
	RemoteReplied RemoteState = "replied"
)

// Outcome is the terminal state of a run. Remote records certainty independently
// of Status. Code retains the capability or runtime error code. Cause retains a local failure
// without encoding it in JSON. Data follows Log's presence, number, and ownership
// rules. Copying an Outcome shares its data bytes.
type Outcome struct {
	Status  RunStatus       `json:"status"`
	Remote  RemoteState     `json:"remote"`
	Code    string          `json:"code,omitempty"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
	Cause   error           `json:"-"`
}

// CommandResult retains a command's exit status and separate untrimmed UTF-8
// output streams. Nonzero status is a completed command, distinct from launch,
// transport, decoding, or cancellation failure.
type CommandResult struct {
	ExitCode int64  `json:"exitCode"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
}
