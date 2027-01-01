package apiclient

import (
	"context"
	"net/http"
)

// ComposePortChoice is the answer for one container port of a compose service.
type ComposePortChoice struct {
	Service       string `json:"service"`
	ContainerPort int    `json:"container_port"`
	Protocol      string `json:"protocol"`
	Mode          string `json:"mode"`
	HostPort      int    `json:"host_port,omitempty"`
	Bind          string `json:"bind,omitempty"`
	Domain        string `json:"domain,omitempty"`
}

// ComposePreviewPort is what the server proposes for a port and the answer it has, if any.
type ComposePreviewPort struct {
	Suggestion ComposePortChoice  `json:"suggestion"`
	Choice     *ComposePortChoice `json:"choice,omitempty"`
}

// ComposeFixOption is one ready answer to a verdict item.
type ComposeFixOption struct {
	Label  string            `json:"label"`
	Choice ComposePortChoice `json:"choice"`
}

// ComposeFix says how to clear a verdict item.
type ComposeFix struct {
	Summary string             `json:"summary"`
	Options []ComposeFixOption `json:"options,omitempty"`
}

// ComposeVerdictItem is one thing that blocks a deploy or needs a decision.
type ComposeVerdictItem struct {
	ID      string      `json:"id"`
	Code    string      `json:"code"`
	Status  string      `json:"status"`
	Service string      `json:"service,omitempty"`
	Key     string      `json:"key,omitempty"`
	Message string      `json:"message"`
	Fix     *ComposeFix `json:"fix,omitempty"`
}

// ComposeNextStep is follow-up work a deploy does not do by itself.
type ComposeNextStep struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Command string `json:"command,omitempty"`
}

type composeChoicesBody struct {
	Choices []ComposePortChoice `json:"choices"`
}

func composeChoicesPath(name string) string {
	// ref: b1d4cf8a9ce8
	return "/api/v1/apps/" + PathEscape(name) + "/compose/choices"
}

// GetComposeChoices calls GET /api/v1/apps/{name}/compose/choices.
func (c *Client) GetComposeChoices(ctx context.Context, name string) ([]ComposePortChoice, error) {
	out, err := getJSON[composeChoicesBody](ctx, c, composeChoicesPath(name))
	return out.Choices, err
}

// SetComposeChoices calls PUT /api/v1/apps/{name}/compose/choices, which redeploys the stack.
func (c *Client) SetComposeChoices(ctx context.Context, name string, choices []ComposePortChoice) (ComposeStackDeploy, error) {
	var out ComposeStackDeploy
	path := policyOverridePath(ctx, composeChoicesPath(name))
	err := c.do(ctx, http.MethodPut, path, composeChoicesBody{Choices: choices}, &out)
	return out, err
}
