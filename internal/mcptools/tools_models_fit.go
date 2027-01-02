package mcptools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

type checkModelFitInput struct {
	Engine        string   `json:"engine,omitempty" jsonschema:"ollama, vllm or llamacpp; or set name"`
	Model         string   `json:"model,omitempty" jsonschema:"model ref; required without name"`
	Name          string   `json:"name,omitempty" jsonschema:"rate a deployed model"`
	Quantization  string   `json:"quantization,omitempty" jsonschema:"vLLM quantization method such as awq"`
	ContextLength int      `json:"context_length,omitempty" jsonschema:"context tokens; 0 is default"`
	GPUCount      int      `json:"gpu_count,omitempty" jsonschema:"number of GPUs; 0 or negative means all"`
	GPUDeviceIDs  []string `json:"gpu_device_ids,omitempty" jsonschema:"GPU indexes or UUIDs"`
	WeightsBytes  int64    `json:"weights_bytes,omitempty" jsonschema:"download size, else estimated"`
	NodeID        *string  `json:"node_id,omitempty" jsonschema:"one node; empty is control plane; omit for all"`
}

func registerModelFitTool(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "check_model_fit",
		Description: "Does a model fit each GPU node's free VRAM? Give engine and model, or name.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in checkModelFitInput) (*mcp.CallToolResult, apiclient.ModelFitReport, error) {
		if in.Name != "" {
			out, err := client.GetModelFit(ctx, in.Name)
			if err != nil {
				return nil, apiclient.ModelFitReport{}, fmt.Errorf("check fit of model %q: %w", in.Name, err)
			}
			return nil, out, nil
		}
		out, err := client.CheckModelFit(ctx, apiclient.ModelFitRequest{
			Engine: in.Engine, Model: in.Model, Quantization: in.Quantization, ContextLength: in.ContextLength,
			GPUCount: in.GPUCount, GPUDeviceIDs: in.GPUDeviceIDs, WeightsBytes: in.WeightsBytes, NodeID: in.NodeID,
		})
		if err != nil {
			return nil, apiclient.ModelFitReport{}, fmt.Errorf("check model fit: %w", err)
		}
		return nil, out, nil
	})
}
