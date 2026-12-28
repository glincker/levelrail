package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type suggestTestGateInput struct {
	App string `json:"app" jsonschema:"app name"`
}

type applyTestGateInput struct {
	App     string `json:"app" jsonschema:"app name"`
	Mode    string `json:"mode" jsonschema:"store, pull_request or gate"`
	Gate    bool   `json:"gate,omitempty" jsonschema:"with mode store, make deploys wait for the test"`
	Digest  string `json:"digest,omitempty" jsonschema:"digest from suggest_test_gate, required for store and pull_request"`
	Confirm bool   `json:"confirm" jsonschema:"must be true after the user reviewed the pipeline"`
}

func registerTestGateTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 20de8979c0c8
	addTool(server, &mcp.Tool{
		Name:        "suggest_test_gate",
		Description: "Detect an app's test command and show the pipeline file that would run it, and whether deploys wait for it.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in suggestTestGateInput) (*mcp.CallToolResult, apiclient.TestGate, error) {
		out, err := client.GetTestGate(ctx, in.App)
		if err != nil {
			return nil, apiclient.TestGate{}, fmt.Errorf("suggest test gate for %q: %w", in.App, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "apply_test_gate",
		Description: "Store the suggested test pipeline, open a pull request with it, or make deploys wait for it.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in applyTestGateInput) (*mcp.CallToolResult, apiclient.TestGate, error) {
		if !in.Confirm {
			return nil, apiclient.TestGate{}, errors.New("set confirm to true after the user has reviewed the pipeline")
		}
		out, err := client.ApplyTestGate(ctx, in.App, apiclient.TestGateRequest{Mode: in.Mode, Gate: in.Gate, Digest: in.Digest})
		if err != nil {
			return nil, apiclient.TestGate{}, fmt.Errorf("apply test gate for %q: %w", in.App, err)
		}
		return nil, out, nil
	})
}
