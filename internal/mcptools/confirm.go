package mcptools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/kit/untrusted"
)

const confirmInputKey = "confirm"

var confirmSchema = map[string]any{
	"type":       "object",
	"properties": map[string]any{confirmInputKey: map[string]any{"type": "boolean", "title": "Proceed"}},
	"required":   []string{confirmInputKey},
}

// confirmMiddleware asks the person behind the client before a destructive tool runs. A client that
// cannot ask is refused only when the token requires confirmation.
func confirmMiddleware(client *apiclient.Client) mcp.Middleware {
	// ref: 7b9460e66f41
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			call, ok := req.(*mcp.CallToolRequest)
			if method != "tools/call" || !ok || call.Params == nil || !needsConfirm(call.Params) {
				return next(ctx, method, req)
			}
			name := call.Params.Name
			if !canElicit(call.Session) {
				required, err := tokenRequiresConfirm(ctx, client)
				if err != nil {
					return refusal(name, "the token's confirmation setting could not be read"), nil
				}
				if required {
					return refusal(name, "this token needs a person to confirm destructive actions and this client cannot ask; use a client with elicitation support, the dashboard or the CLI"), nil
				}
				return next(ctx, method, req)
			}
			answer, answered := call.Params.InputResponses[confirmInputKey]
			if !answered {
				return &mcp.CallToolResult{InputRequests: mcp.InputRequestMap{confirmInputKey: &mcp.ElicitParams{
					Message: confirmMessage(call.Params), RequestedSchema: confirmSchema,
				}}}, nil
			}
			res, ok := answer.(*mcp.ElicitResult)
			if !ok || res.Action != "accept" || res.Content[confirmInputKey] != true {
				return refusal(name, "not confirmed, nothing changed"), nil
			}
			return next(ctx, method, req)
		}
	}
}

// needsConfirm is true for destructive tools, except a dry run that changes nothing.
func needsConfirm(p *mcp.CallToolParamsRaw) bool {
	m, ok := toolTable[p.Name]
	if !ok || m.Class != ClassDestructive {
		return false
	}
	var args struct {
		DryRun bool `json:"dry_run"`
	}
	_ = json.Unmarshal(p.Arguments, &args)
	return !args.DryRun
}

func canElicit(s *mcp.ServerSession) bool {
	if s == nil {
		return false
	}
	p := s.InitializeParams()
	return p != nil && p.Capabilities != nil && p.Capabilities.Elicitation != nil
}

func tokenRequiresConfirm(ctx context.Context, client *apiclient.Client) (bool, error) {
	who, err := client.Whoami(ctx)
	if err != nil {
		// A server without whoami has no such setting to enforce.
		var apiErr *apiclient.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return false, nil
		}
		return false, fmt.Errorf("whoami: %w", err)
	}
	return who.ConfirmDestructive, nil
}

// confirmMessage is the plan the person sees: the tool and its arguments with secrets masked.
func confirmMessage(p *mcp.CallToolParamsRaw) string {
	limits := untrusted.LimitsFromEnv()
	args := untrusted.Sanitize(secretmask.RedactText(secretmask.Mask(string(p.Arguments))), limits.Field)
	return fmt.Sprintf("The agent wants to run %s, which can delete or overwrite data or take services offline.\nArguments: %s", p.Name, args)
}

func refusal(tool, reason string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf("%s refused: %s", tool, reason)}}}
}
