package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHumanInvocationMasksEnvironmentAndQuotesLiteralValues(t *testing.T) {
	parameters := []domain.Parameter{
		cliParameter(t, domain.ParameterSpec{
			Name:        "token",
			Kind:        domain.StringKind,
			Environment: "TOKEN",
		}),
		cliParameter(t, domain.ParameterSpec{
			Name: "title",
			Kind: domain.StringKind,
		}),
		cliParameter(t, domain.ParameterSpec{
			Name: "tags",
			Kind: domain.StringListKind,
		}),
	}
	action := cliCapability(t, domain.ActionKind, "inspect", "", parameters)
	inputs := map[string]domain.Input{
		"title": domain.TextInput(""),
		"tags":  domain.TextInput(`["a b", "'"]`),
	}
	invocation, err := domain.NewPreparedInvocation(domain.Target{
		Serial:  "phone",
		Package: "com.example.debug",
	}, action, inputs, domain.ArgumentContext{
		Environment: map[string]string{
			"TOKEN": "secret",
		},
	})
	require.NoError(t, err)
	var stdout, stderr bytes.Buffer
	p := presentation{
		stdout: &stdout,
		stderr: &stderr,
	}

	err = p.invocation(invocation)

	require.NoError(t, err)
	assert.Empty(t, stdout.String())
	assert.Equal(
		t,
		"quack run --device phone --app com.example.debug --kind action inspect 'token=***' title= 'tags=[\"a b\",\"'\"'\"'\"]'\n",
		stderr.String(),
	)
	value, _ := invocation.Arguments()["token"].Value.AsString()
	assert.Equal(t, "secret", value)
}

func TestJSONInvocationMasksExpandedListWithoutMaskingAppOutput(t *testing.T) {
	parameter := cliParameter(t, domain.ParameterSpec{
		Name: "tags",
		Kind: domain.StringListKind,
	})
	action := cliCapability(t, domain.ActionKind, "inspect", "", []domain.Parameter{
		parameter,
	})
	catalog, err := domain.NewCatalog([]domain.Capability{
		action,
	})
	require.NoError(t, err)
	client := &actionClient{
		catalog: catalog,
		outcome: domain.Outcome{
			Status:  domain.RunOK,
			Remote:  domain.RemoteReplied,
			Message: "secret",
			Data:    json.RawMessage(`"secret"`),
		},
	}
	var stdout, stderr bytes.Buffer
	p := presentation{
		stdout: &stdout,
		stderr: &stderr,
		jsonl:  true,
	}
	request := domain.Invocation{
		Name: "inspect",
		Inputs: map[string]domain.Input{
			"tags": domain.TextInput(`["${TOKEN}"]`),
		},
	}

	status := p.runAction(context.Background(), runner.Runner{
		Catalog:  client,
		Executor: client,
	}, request, map[string]string{
		"TOKEN": "secret",
	})

	assert.Equal(t, 0, status)
	assert.Empty(t, stderr.String())
	assert.Equal(
		t,
		`{"type":"invocation","device":"phone","app":"com.example.debug","kind":"action","name":"inspect","arguments":{"tags":"***"}}
{"type":"log","message":"started","data":1.000000000000000001e-20}
{"type":"outcome","status":"ok","remote":"replied","message":"secret","data":"secret"}
`,
		stdout.String(),
	)
}

func TestCatalogFilterUsesNameDescriptionAndKind(t *testing.T) {
	capabilities := []domain.Capability{
		cliCapability(t, domain.ActionKind, "inspect", "Read settings", nil),
		cliCapability(t, domain.ActionKind, "reset", "Reset preferences", nil),
		cliCapability(t, domain.RecipeKind, "inspect", "Recipe", nil),
	}
	catalog, err := domain.NewCatalog(capabilities)
	require.NoError(t, err)
	var stdout, stderr bytes.Buffer
	p := presentation{
		stdout: &stdout,
		stderr: &stderr,
		jsonl:  true,
	}

	err = p.catalog(domain.Target{
		Serial:  "phone",
		Package: "com.example.debug",
	}, catalog, domain.ActionKind, "SETTINGS")

	require.NoError(t, err)
	assert.Empty(t, stderr.String())
	assert.Equal(
		t,
		`{"type":"catalog","device":"phone","app":"com.example.debug","capabilities":[{"name":"inspect","kind":"action","description":"Read settings","source":"com.example.debug","parameters":[]}]}
`,
		stdout.String(),
	)
}

func TestHumanCatalogExplainsParameterInput(t *testing.T) {
	empty, err := domain.StringValue("")
	require.NoError(t, err)
	parameter := cliParameter(t, domain.ParameterSpec{
		Name:        "title",
		Description: "Display title",
		Kind:        domain.StringKind,
		Required:    true,
		Default:     empty,
		Environment: "TITLE",
		Hints: []string{
			"hello",
		},
	})
	catalog, err := domain.NewCatalog([]domain.Capability{
		cliCapability(t, domain.ActionKind, "inspect", "Read settings", []domain.Parameter{
			parameter,
		}),
	})
	require.NoError(t, err)
	var stdout, stderr bytes.Buffer
	p := presentation{
		stdout: &stdout,
		stderr: &stderr,
	}

	err = p.catalog(domain.Target{
		Serial:  "phone",
		Package: "com.example.debug",
	}, catalog, "", "")

	require.NoError(t, err)
	assert.Equal(
		t,
		"Device phone, app com.example.debug\naction inspect\n  Read settings\n  title <string> required default=\"\" env=TITLE\n    Display title\n    hints=[\"hello\"]\n",
		stdout.String(),
	)
}

func TestPreparationDiagnosticPreservesProblemFieldsWithoutValues(t *testing.T) {
	var stdout, stderr bytes.Buffer
	p := presentation{
		stdout: &stdout,
		stderr: &stderr,
		jsonl:  true,
	}
	problem := &domain.ArgumentError{
		Target: domain.Target{
			Serial:  "phone",
			Package: "com.example.debug",
		},
		Capability: cliCapability(t, domain.ActionKind, "inspect", "", nil).ID(),
		Problems: []domain.ArgumentProblem{
			{
				Category:  domain.MissingValueCategory,
				Parameter: "token",
				Field:     "value",
				Source:    domain.AbsentSource,
			},
		},
	}

	status := p.fail("preparation", problem, 1)

	assert.Equal(t, 1, status)
	assert.Empty(t, stdout.String())
	assert.Equal(
		t,
		`{"type":"diagnostic","level":"error","code":"arguments","message":"cannot prepare action \"inspect\" on phone com.example.debug\nmissing required argument \"token\"","problems":[{"code":"missing_value","parameter":"token","field":"value","source":"absent"}]}
`,
		stderr.String(),
	)
}

func TestFailedInvocationPresentationDoesNotExecute(t *testing.T) {
	client := &actionClient{
		catalog: actionCatalog(t),
	}
	var stderr bytes.Buffer
	p := presentation{
		stdout: rejectingWriter{},
		stderr: &stderr,
		jsonl:  true,
	}

	status := p.runAction(context.Background(), runner.Runner{
		Catalog:  client,
		Executor: client,
	}, domain.Invocation{
		Name: "inspect",
	}, nil)

	assert.Equal(t, 1, status)
	assert.False(t, client.executed)
	assert.Equal(t, `{"type":"diagnostic","level":"error","code":"presentation","message":"output closed"}
`, stderr.String())
}

type rejectingWriter struct{}

func (w rejectingWriter) Write(data []byte) (int, error) {
	return 0, errors.New("output closed")
}

func TestHumanInvocationEscapesLiteralPlaceholders(t *testing.T) {
	defaultTitle, err := domain.StringValue("${TOKEN}")
	require.NoError(t, err)
	parameters := []domain.Parameter{
		cliParameter(t, domain.ParameterSpec{
			Name:    "title",
			Kind:    domain.StringKind,
			Default: defaultTitle,
		}),
		cliParameter(t, domain.ParameterSpec{
			Name: "tags",
			Kind: domain.StringListKind,
		}),
	}
	action := cliCapability(t, domain.ActionKind, "inspect", "", parameters)
	inputs := map[string]domain.Input{
		"tags": domain.TextInput(`["$${TOKEN}"]`),
	}
	invocation, err := domain.NewPreparedInvocation(domain.Target{
		Serial:  "phone",
		Package: "com.example.debug",
	}, action, inputs, domain.ArgumentContext{})
	require.NoError(t, err)
	var stdout, stderr bytes.Buffer
	p := presentation{
		stdout: &stdout,
		stderr: &stderr,
	}

	err = p.invocation(invocation)

	require.NoError(t, err)
	assert.Equal(
		t,
		"quack run --device phone --app com.example.debug --kind action inspect 'title=$${TOKEN}' 'tags=[\"$${TOKEN}\"]'\n",
		stderr.String(),
	)
}

func TestFailedOutcomePresentationKeepsCompletedExecution(t *testing.T) {
	client := &actionClient{
		catalog: actionCatalog(t),
		outcome: domain.Outcome{
			Status:  domain.RunOK,
			Remote:  domain.RemoteReplied,
			Message: "done",
		},
	}
	var stderr bytes.Buffer
	p := presentation{
		stdout: rejectingWriter{},
		stderr: &stderr,
	}

	status := p.runAction(context.Background(), runner.Runner{
		Catalog:  client,
		Executor: client,
	}, domain.Invocation{
		Name: "inspect",
	}, nil)

	assert.Equal(t, 1, status)
	assert.True(t, client.executed)
	assert.Equal(
		t,
		"quack run --device phone --app com.example.debug --kind action inspect\nstarted\n1.000000000000000001e-20\nerror: output closed\n",
		stderr.String(),
	)
}

func TestCatalogDefinitionFailureIsNotCommandSyntaxFailure(t *testing.T) {
	var stdout, stderr bytes.Buffer
	p := presentation{
		stdout: &stdout,
		stderr: &stderr,
		jsonl:  true,
	}
	problem := fmt.Errorf("result.capabilities[0].id: %w", &domain.CapabilityError{
		Code:  domain.InvalidCapabilityID,
		Kind:  domain.ActionKind,
		Name:  "invalid name",
		Field: "name",
	})

	status := p.fail("catalog", problem, 1)

	assert.Equal(t, 1, status)
	assert.Empty(t, stdout.String())
	assert.Equal(
		t,
		`{"type":"diagnostic","level":"error","code":"invalid_capability_id","message":"result.capabilities[0].id: invalid_capability_id: capability action \"invalid name\": name parameter \"\""}
`,
		stderr.String(),
	)
}
