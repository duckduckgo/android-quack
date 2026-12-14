package protocol

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"strconv"
)

const maxRequestBytes = 64 * 1024

// RunRequest encodes a valid prepared invocation as a fresh JSON line. Scalar
// arguments use text and string lists use arrays. Absent arguments are omitted.
// Requests exceeding 64 KiB before the newline return an error. Zero invocations
// and prepared recipes also return an error. No bytes are returned on failure.
func RunRequest(invocation domain.PreparedInvocation) ([]byte, error) {
	if !invocation.Valid() || invocation.Capability().ID().Kind() != domain.ActionKind {
		return nil, fmt.Errorf("invocation must be a prepared action")
	}
	payload, err := json.Marshal(callRequest(invocation))
	if err != nil {
		return nil, err
	}
	if len(payload) > maxRequestBytes {
		return nil, fmt.Errorf("request exceeds %d bytes", maxRequestBytes)
	}
	return append(payload, '\n'), nil
}

type actionRequest struct {
	Method string         `json:"method"`
	ID     string         `json:"id"`
	Args   map[string]any `json:"args"`
}

func callRequest(invocation domain.PreparedInvocation) actionRequest {
	request := actionRequest{
		Method: "run_capability",
		ID:     invocation.Capability().ID().Name(),
		Args:   map[string]any{},
	}
	for name, arg := range invocation.Arguments() {
		value := arg.Value
		switch value.Kind() {
		case domain.StringKind:
			request.Args[name], _ = value.AsString()
		case domain.IntKind:
			v, _ := value.AsInt()
			request.Args[name] = strconv.FormatInt(int64(v), 10)
		case domain.LongKind:
			v, _ := value.AsLong()
			request.Args[name] = strconv.FormatInt(v, 10)
		case domain.DoubleKind:
			v, _ := value.AsDouble()
			request.Args[name] = strconv.FormatFloat(v, 'g', -1, 64)
		case domain.BoolKind:
			v, _ := value.AsBool()
			request.Args[name] = strconv.FormatBool(v)
		case domain.StringListKind:
			v, _ := value.AsStringList()
			request.Args[name] = append([]string{}, v...)
		}
	}
	return request
}

// ReadReply reads ordered logs and returns the first app outcome. It accepts only
// app ok and error statuses. A nil callback discards logs. Callbacks run inline;
// their first error stops reading and is returned unchanged. Each delivered log
// and returned outcome owns its data bytes. Frames after the terminal reply remain
// unread. A failure returns a zero outcome; earlier logs remain delivered.
//
// ReadReply checks ctx before each frame. It does not interrupt blocked reads or
// close the reader. The caller owns transport cancellation and callback blocking.
func ReadReply(ctx context.Context, reader *bufio.Reader, onLog func(log domain.Log) error) (domain.Outcome, error) {
	for {
		if err := ctx.Err(); err != nil {
			return domain.Outcome{}, err
		}
		line, err := ReadFrame(reader)
		if err != nil {
			return domain.Outcome{}, err
		}
		fields, err := protocolObject(line, "action frame")
		if err != nil {
			return domain.Outcome{}, err
		}
		var kind, message string
		if err := protocolField(fields, "type", "action frame.type", &kind, true); err != nil {
			return domain.Outcome{}, err
		}
		if err := protocolField(fields, "message", "action frame.message", &message, true); err != nil {
			return domain.Outcome{}, err
		}
		switch kind {
		case "log":
			if onLog != nil {
				if err := onLog(domain.Log{
					Message: message,
					Data:    fields["data"],
				}); err != nil {
					return domain.Outcome{}, err
				}
			}
		case "result":
			reply := domain.Outcome{
				Request: domain.RequestAnswered,
				Message: message,
				Data:    fields["data"],
			}
			if err := protocolField(fields, "status", "result.status", &reply.Status, true); err != nil {
				return domain.Outcome{}, err
			}
			switch reply.Status {
			case "ok":
				if _, present := fields["code"]; present {
					return domain.Outcome{}, fmt.Errorf("result.code: unexpected for successful result")
				}
			case "error":
				if err := protocolField(fields, "code", "result.code", &reply.Code, true); err != nil {
					return domain.Outcome{}, err
				}
				if reply.Code == "" {
					return domain.Outcome{}, fmt.Errorf("result.code: expected a nonempty error code")
				}
			default:
				return domain.Outcome{}, fmt.Errorf("result.status: unsupported status %q", reply.Status)
			}
			return reply, nil
		default:
			return domain.Outcome{}, fmt.Errorf("action frame.type: unexpected frame %q", kind)
		}
	}
}
