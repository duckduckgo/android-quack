package recipe

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/duckduckgo/android-quack/quack-cli/internal/command"
	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
)

type helperArguments struct {
	Text         string          `json:"text"`
	Name         string          `json:"name"`
	Milliseconds json.Number     `json:"milliseconds"`
	Message      string          `json:"message"`
	Data         json.RawMessage `json:"data"`
}

func (s *executionSession) helper(
	ctx context.Context,
	invocation domain.PreparedInvocation,
	name string,
	args helperArguments,
	onEvent func(event domain.Event) error,
) domain.Outcome {
	result := domain.Outcome{
		Status: domain.RunOK,
		Remote: domain.RemoteNotSent,
	}
	failure := func(code string, err error) domain.Outcome {
		status := domain.RunError
		if ctx.Err() != nil {
			status = domain.RunCanceled
			code = ""
			err = ctx.Err()
		}
		return domain.Outcome{
			Status:  status,
			Remote:  domain.RemoteNotSent,
			Code:    code,
			Message: err.Error(),
			Cause:   err,
		}
	}
	if s.fatal != nil {
		return *s.fatal
	}
	if ctx.Err() != nil {
		return failure("", ctx.Err())
	}

	emit := func(log domain.Log) error {
		if onEvent != nil {
			return onEvent(log)
		}
		return nil
	}
	data := func(value any) domain.Outcome {
		encoded, err := json.Marshal(value)
		if err != nil {
			return failure("helper_failed", err)
		}
		result.Data = encoded
		return result
	}
	switch name {
	case "env":
		value, present := s.facts.Environment[args.Name]
		if present {
			if !utf8.ValidString(value) {
				return failure("env_failed", errors.New("environment value must be UTF-8"))
			}
			s.remember(value)
			return data(value)
		}
		return result
	case "target":
		return data(map[string]string{
			"serial":  invocation.Target().Serial,
			"package": invocation.Target().Package,
		})
	case "log":
		if !utf8.ValidString(args.Message) {
			return failure("invalid_helper_arguments", errors.New("log message must be UTF-8"))
		}
		if err := emit(domain.Log{
			Message: args.Message,
			Data:    args.Data,
		}); err != nil {
			return domain.Outcome{
				Status:  domain.RunDeliveryFailed,
				Remote:  domain.RemoteNotSent,
				Message: err.Error(),
				Cause:   err,
			}
		}
		return result
	case "wait":
		milliseconds, err := strconv.ParseInt(string(args.Milliseconds), 10, 64)
		if err != nil || milliseconds < 0 {
			return failure("invalid_helper_arguments", errors.New("wait milliseconds must be a nonnegative signed 64-bit integer"))
		}
		// Chunking avoids overflowing time.Duration for valid millisecond values.
		for milliseconds > 0 {
			chunk := min(milliseconds, int64(24*time.Hour/time.Millisecond))
			timer := time.NewTimer(time.Duration(chunk) * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return failure("", ctx.Err())
			case <-timer.C:
			}
			milliseconds -= chunk
		}
		return result
	case "openApp":
		if s.facts.Platform == nil {
			return failure("open_app_failed", errors.New("device helpers are unavailable"))
		}
		if err := s.facts.Platform.Open(ctx, invocation.Target()); err != nil {
			return failure("open_app_failed", err)
		}
		return result
	case "host", "shell":
		if !command.ValidText(args.Text) {
			return failure("invalid_helper_arguments", errors.New("command text must be valid UTF-8 without NUL"))
		}
		cwd := s.facts.Cwd
		if name == "host" && (!filepath.IsAbs(cwd) || !command.ValidText(cwd)) {
			return failure("host_failed", errors.New("host working directory must be absolute"))
		}
		display := name + ": " + s.mask(args.Text)
		if name == "host" {
			display += " [cwd: " + s.mask(cwd) + "]"
		}
		if err := emit(domain.Log{
			Message: display,
		}); err != nil {
			return domain.Outcome{
				Status:  domain.RunDeliveryFailed,
				Remote:  domain.RemoteNotSent,
				Message: err.Error(),
				Cause:   err,
			}
		}
		var value domain.CommandResult
		var err error
		if name == "host" {
			environment := maps.Clone(s.facts.Environment)
			if environment == nil {
				environment = map[string]string{}
			}
			maps.Copy(environment, s.facts.TargetVariables)
			value, err = command.Run(ctx, args.Text, cwd, environment)
		} else {
			if s.facts.Platform == nil {
				return failure("shell_failed", errors.New("device helpers are unavailable"))
			}
			value, err = s.facts.Platform.Shell(ctx, invocation.Target(), args.Text)
		}
		if err != nil {
			return failure(name+"_failed", err)
		}
		return data(value)
	default:
		return failure("invalid_helper_arguments", errors.New("unknown recipe helper"))
	}
}

func (s *executionSession) remember(value string) {
	if value != "" {
		s.secrets[value] = true
	}
}

func (s *executionSession) rememberArguments(invocation domain.PreparedInvocation) {
	for _, arg := range invocation.Arguments() {
		if !arg.EnvironmentDerived {
			continue
		}
		if value, ok := arg.Value.AsString(); ok {
			s.remember(value)
		}
		if values, ok := arg.Value.AsStringList(); ok {
			for _, value := range values {
				s.remember(value)
			}
		}
		// Scalars keep the resolver's provenance too, even when authored as numbers.
		if arg.Value.Kind() != domain.StringKind && arg.Value.Kind() != domain.StringListKind {
			encoded, err := stringifyJSON(s.vm, preparedValue(s.vm, arg.Value))
			if err == nil {
				s.remember(string(encoded))
			}
		}
	}
}

func (s *executionSession) mask(text string) string {
	values := make([]string, 0, len(s.secrets))
	for value := range s.secrets {
		values = append(values, value)
	}
	sort.Slice(values, func(i int, j int) bool {
		return len(values[i]) > len(values[j])
	})
	// Replace longer secrets first to avoid partially masking a containing value.
	for _, value := range values {
		text = strings.ReplaceAll(text, value, "***")
	}
	return text
}
