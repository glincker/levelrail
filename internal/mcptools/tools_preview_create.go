package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type createPreviewInput struct {
	Name    string            `json:"name" jsonschema:"app name"`
	PR      int               `json:"pr_number" jsonschema:"pull request number"`
	Image   string            `json:"image,omitempty" jsonschema:"built image"`
	Images  map[string]string `json:"images,omitempty" jsonschema:"image per service, for a compose app"`
	Branch  string            `json:"branch,omitempty"`
	SHA     string            `json:"sha,omitempty" jsonschema:"commit of the image"`
	Confirm string            `json:"confirm" jsonschema:"must equal name"`
}

type createPreviewOutput struct {
	PR     int    `json:"pr_number"`
	Status string `json:"status"`
	Reason string `json:"status_reason,omitempty"`
	Domain string `json:"domain,omitempty"`
}

func registerPreviewCreateTools(server *mcp.Server, client *apiclient.Client) {
	// ref: a96be69063f4
	addTool(server, &mcp.Tool{
		Name:        "create_preview",
		Description: "Deploy built images as a pull request preview. Needs confirm equal to the app name.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createPreviewInput) (*mcp.CallToolResult, createPreviewOutput, error) {
		if err := checkPreviewAction("create_preview", previewActionInput{Name: in.Name, PR: in.PR, Confirm: in.Confirm}); err != nil {
			return nil, createPreviewOutput{}, err
		}
		p, err := client.CreatePreviewFromImage(ctx, in.Name, apiclient.ImagePreviewRequest{
			PRNumber: in.PR, Image: in.Image, Images: in.Images, Branch: in.Branch, SHA: in.SHA,
		})
		if err != nil {
			return nil, createPreviewOutput{}, fmt.Errorf("create preview %d of app %q: %w", in.PR, in.Name, err)
		}
		return nil, createPreviewOutput{PR: p.PRNumber, Status: p.Status, Reason: p.StatusReason, Domain: p.Domain}, nil
	})
}
