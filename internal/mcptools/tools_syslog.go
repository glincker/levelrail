package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerSyslogTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "syslog_status",
		Description: "Whether the LAN syslog receiver listens, which devices sent lines and what was dropped. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.SyslogStatus, error) {
		r, err := client.GetSyslogStatus(ctx)
		if err != nil {
			return nil, apiclient.SyslogStatus{}, fmt.Errorf("get syslog status: %w", err)
		}
		return nil, r, nil
	})
}
