package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerAccountTools registers read-only views of the calling account. No
// tool here changes the account, and none returns a token secret.
func registerAccountTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "whoami",
		Description: "This connection's identity: kind, name, abilities, expiry.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.WhoamiResource, error) {
		who, err := client.Whoami(ctx)
		if err != nil {
			return nil, apiclient.WhoamiResource{}, fmt.Errorf("whoami: %w", err)
		}
		return nil, who, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_my_access",
		Description: "Your tier, teams, IAM policies, sign-in providers and capabilities.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.MyAccessResource, error) {
		access, err := client.MyAccess(ctx)
		if err != nil {
			return nil, apiclient.MyAccessResource{}, fmt.Errorf("get my access: %w", err)
		}
		return nil, access, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_my_sessions",
		Description: "List this account's live browser sessions. Needs a user token with read:sensitive.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []apiclient.Session, error) {
		creds, err := client.MyCredentials(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list my sessions: %w", err)
		}
		return nil, creds.Sessions, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_my_tokens",
		Description: "Active API tokens: abilities, expiry, last use. Needs user token, read:sensitive.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []apiclient.SessionToken, error) {
		creds, err := client.MyCredentials(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list my tokens: %w", err)
		}
		return nil, creds.Tokens, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_my_activity",
		Description: "Your sign-ins, token use and security changes, newest first. kind=all adds more.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in myActivityInput) (*mcp.CallToolResult, apiclient.MyActivity, error) {
		kind := in.Kind
		if in.All && kind == "" {
			kind = "all"
		}
		feed, err := client.MyActivity(ctx, apiclient.MyActivityOptions{Limit: in.Limit, Kind: kind, Cursor: in.Cursor})
		if err != nil {
			return nil, apiclient.MyActivity{}, fmt.Errorf("list my activity: %w", err)
		}
		return nil, feed, nil
	})
}

type myActivityInput struct {
	Limit  int    `json:"limit,omitempty" jsonschema:"rows to return, 1 to 100, default 25"`
	Kind   string `json:"kind,omitempty" jsonschema:"sign_in, security, sessions, tokens, token_use, account or failed"`
	Cursor string `json:"cursor,omitempty" jsonschema:"the next_cursor of a previous page"`
	All    bool   `json:"all,omitempty" jsonschema:"include raw API requests"`
}
