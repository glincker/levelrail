package mcptools

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	appNotFoundText = "app not found"
	maxNameHints    = 3
	// maxNameEdits is how far a typo may be from a real name to be suggested.
	maxNameEdits = 2
)

// nameHintMiddleware adds close app names to a tool's "app not found" error.
// It lists with the caller's own token, so it never names an app they cannot read.
func nameHintMiddleware(client *apiclient.Client) mcp.Middleware {
	// ref: a47b835f1319
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			res, err := next(ctx, method, req)
			call, ok := req.(*mcp.CallToolRequest)
			if err != nil || method != "tools/call" || !ok || call.Params == nil {
				return res, err
			}
			result, ok := res.(*mcp.CallToolResult)
			if !ok || !result.IsError || len(result.Content) == 0 {
				return res, err
			}
			text, ok := result.Content[0].(*mcp.TextContent)
			if !ok || !strings.Contains(text.Text, appNotFoundText) {
				return res, err
			}
			asked := askedAppName(call.Params.Arguments)
			if asked == "" {
				return res, err
			}
			apps, lerr := client.ListApps(ctx)
			if lerr != nil {
				return res, err
			}
			names := make([]string, 0, len(apps))
			for _, a := range apps {
				names = append(names, a.Name)
			}
			if near := closeNames(asked, names); len(near) > 0 {
				text.Text += "; did you mean: " + strings.Join(near, ", ") + "?"
			}
			return result, nil
		}
	}
}

func askedAppName(raw json.RawMessage) string {
	var args map[string]any
	if json.Unmarshal(raw, &args) != nil {
		return ""
	}
	for _, key := range []string{"app", "app_name", "name"} {
		if s, ok := args[key].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// closeNames returns the nearest names first: typos and partial names.
func closeNames(asked string, names []string) []string {
	asked = strings.ToLower(asked)
	score := map[string]int{}
	var out []string
	for _, n := range names {
		lower := strings.ToLower(n)
		d := nameDistance(asked, lower)
		if lower == asked || (d > maxNameEdits && !strings.Contains(lower, asked)) {
			continue
		}
		score[n] = d
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b string) int {
		if score[a] != score[b] {
			return score[a] - score[b]
		}
		return strings.Compare(a, b)
	})
	return out[:min(len(out), maxNameHints)]
}

func nameDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
