package mcptools

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type previewComposeInput struct {
	Name     string                        `json:"name,omitempty" jsonschema:"keep this app's choices"`
	Compose  string                        `json:"compose" jsonschema:"raw Compose YAML text"`
	Profiles []string                      `json:"profiles,omitempty"`
	Choices  []apiclient.ComposePortChoice `json:"choices,omitempty" jsonschema:"service, container_port, protocol, mode (domain|keep|skip|file), domain, host_port"`
}

type composeChoicesOutput struct {
	Choices []apiclient.ComposePortChoice `json:"choices"`
}

type setComposeChoicesInput struct {
	Name    string                        `json:"name" jsonschema:"compose app name"`
	Choices []apiclient.ComposePortChoice `json:"choices" jsonschema:"as in preview_compose"`
	Confirm bool                          `json:"confirm" jsonschema:"must be true; redeploys"`
}

// withBareChoices lists choices as a plain array: their fields are described once,
// on preview_compose, instead of repeating the item schema in every tool.
func withBareChoices[In any](t *mcp.Tool) *mcp.Tool {
	// ref: bd132863536c
	schema, err := jsonschema.For[In](&jsonschema.ForOptions{
		TypeSchemas: map[reflect.Type]*jsonschema.Schema{reflect.TypeFor[[]apiclient.ComposePortChoice](): {Type: "array"}},
	})
	if err == nil {
		t.InputSchema = schema
	}
	return t
}

// refuseOpenPorts stops an agent before anything is sent; the server refuses it too.
func refuseOpenPorts(choices []apiclient.ComposePortChoice) error {
	for _, c := range choices {
		if c.Mode == "keep" && c.Bind != "" && c.Bind != "private" {
			return fmt.Errorf("%s:%d asks for a %q port: an agent cannot open a port to the network, a person makes this choice in the dashboard or CLI", c.Service, c.ContainerPort, c.Bind)
		}
	}
	return nil
}

// requireChoiceSupport stops an older server from silently dropping choices.
func requireChoiceSupport(ctx context.Context, client *apiclient.Client, yaml []byte, choices []apiclient.ComposePortChoice) error {
	res, err := client.PreviewCompose(ctx, yaml, nil, "", choices)
	if err != nil {
		return fmt.Errorf("check port choices: %w", err)
	}
	if res.Verdict == "" {
		return errors.New("this server does not support port choices, upgrade it or deploy without choices")
	}
	return nil
}

func registerComposeChoiceTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, withBareChoices[previewComposeInput](&mcp.Tool{
		Name:        "preview_compose",
		Description: "Check Compose YAML without deploying: problems and fixes.",
	}), func(ctx context.Context, _ *mcp.CallToolRequest, in previewComposeInput) (*mcp.CallToolResult, apiclient.ComposePreview, error) {
		if err := refuseOpenPorts(in.Choices); err != nil {
			return nil, apiclient.ComposePreview{}, err
		}
		out, err := client.PreviewCompose(ctx, []byte(in.Compose), in.Profiles, in.Name, in.Choices)
		if err != nil {
			return nil, apiclient.ComposePreview{}, fmt.Errorf("preview compose: %w", err)
		}
		if len(in.Choices) > 0 && out.Verdict == "" {
			return nil, apiclient.ComposePreview{}, errors.New("this server does not support port choices")
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_compose_choices",
		Description: "Read a compose app's port choices.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in composeAppInput) (*mcp.CallToolResult, composeChoicesOutput, error) {
		choices, err := client.GetComposeChoices(ctx, in.Name)
		if err != nil {
			return nil, composeChoicesOutput{}, fmt.Errorf("get port choices of %q: %w", in.Name, err)
		}
		if choices == nil {
			choices = []apiclient.ComposePortChoice{}
		}
		return nil, composeChoicesOutput{Choices: choices}, nil
	})

	addTool(server, withBareChoices[setComposeChoicesInput](&mcp.Tool{
		Name:        "set_compose_choices",
		Description: "Save a compose app's port choices and redeploy. Private ports only. Needs confirm=true.",
	}), func(ctx context.Context, _ *mcp.CallToolRequest, in setComposeChoicesInput) (*mcp.CallToolResult, apiclient.ComposeStackDeploy, error) {
		if !in.Confirm {
			return nil, apiclient.ComposeStackDeploy{}, errors.New("set_compose_choices needs confirm=true")
		}
		if len(in.Choices) == 0 {
			return nil, apiclient.ComposeStackDeploy{}, errors.New("set_compose_choices needs at least one choice")
		}
		if err := refuseOpenPorts(in.Choices); err != nil {
			return nil, apiclient.ComposeStackDeploy{}, err
		}
		out, err := client.SetComposeChoices(ctx, in.Name, in.Choices)
		if err != nil {
			return nil, apiclient.ComposeStackDeploy{}, fmt.Errorf("set port choices of %q: %w", in.Name, err)
		}
		return nil, out, nil
	})
}
