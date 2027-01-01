package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/proxmox"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerProxmoxTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 40fb82798372
	addTool(server, &mcp.Tool{
		Name:        "proxmox_backups",
		Description: "Newest backup of every Proxmox guest (ok, stale, failed, missing) and recent failed tasks. Read-only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, proxmox.Backups, error) {
		r, err := client.ProxmoxBackups(ctx)
		if err != nil {
			return nil, proxmox.Backups{}, fmt.Errorf("proxmox backups: %w", err)
		}
		return nil, r, nil
	})
}
