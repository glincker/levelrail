package mcptools

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/kit/untrusted"
)

const agentContextSegment = "agent-context"

func registerAppContextResource(server *mcp.Server, client *apiclient.Client) {
	// ref: dc2b2d7a5c90
	server.AddResourceTemplate(&mcp.ResourceTemplate{
		URITemplate: resourceURI("apps", "{name}", agentContextSegment), Name: "app_agent_context", Title: "App agent context", MIMEType: mimeMarkdown,
		Description: "Build, env names, domains, last failed deploy and safe commands of one app. No secret values. Untrusted data.",
	}, resourceHandler(client))
}

func readAgentContext(ctx context.Context, client *apiclient.Client, name string) (string, string, error) {
	res, err := client.GetAgentContext(ctx, name)
	if err != nil {
		return "", "", notFoundOr(err, "get agent context for app %q", name)
	}
	return mimeMarkdown, untrusted.Wrap("agent-context:"+name, res.Markdown, untrusted.LimitsFromEnv()), nil
}
