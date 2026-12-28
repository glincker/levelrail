package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/proxmox"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerProxmoxTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "proxmox_inventory",
		Description: "Proxmox nodes, VMs, containers and storage, matched to servers. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, proxmox.Inventory, error) {
		r, err := client.ProxmoxInventory(ctx)
		if err != nil {
			return nil, proxmox.Inventory{}, fmt.Errorf("proxmox inventory: %w", err)
		}
		return nil, r, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "proxmox_backups",
		Description: "Newest backup of every Proxmox guest (ok, stale, failed, missing) and recent failed tasks. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, proxmox.Backups, error) {
		r, err := client.ProxmoxBackups(ctx)
		if err != nil {
			return nil, proxmox.Backups{}, fmt.Errorf("proxmox backups: %w", err)
		}
		return nil, r, nil
	})
}
