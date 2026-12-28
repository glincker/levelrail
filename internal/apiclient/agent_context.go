package apiclient

import "context"

// AgentContextResource is the part of GET /api/v1/apps/{name}/agent-context clients read.
type AgentContextResource struct {
	App      string   `json:"app"`
	EnvNames []string `json:"env_names"`
	Domains  []string `json:"domains"`
	Commands []string `json:"commands"`
	Markdown string   `json:"markdown"`
}

// GetAgentContext calls GET /api/v1/apps/{name}/agent-context.
func (c *Client) GetAgentContext(ctx context.Context, name string) (AgentContextResource, error) {
	// ref: add00bc597fa
	return getJSON[AgentContextResource](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/agent-context")
}
