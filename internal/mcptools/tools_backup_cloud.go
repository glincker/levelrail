package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type connectCloudBackupInput struct {
	Session  string `json:"session,omitempty" jsonschema:"finish a started sign-in; omit to start one"`
	Provider string `json:"provider,omitempty" jsonschema:"onedrive; gdrive and dropbox need a client secret, use the dashboard or CLI"`
	Name     string `json:"name,omitempty" jsonschema:"target name"`
	Folder   string `json:"folder,omitempty"`
	ClientID string `json:"client_id,omitempty" jsonschema:"client id of your own OAuth app"`
}

type connectCloudBackupOutput struct {
	Started *apiclient.CloudConnectStarted `json:"started,omitempty"`
	Status  *apiclient.CloudConnectStatus  `json:"status,omitempty"`
}

func registerCloudBackupTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 27bc59fa1239
	addTool(server, &mcp.Tool{
		Name:        "connect_cloud_backup_target",
		Description: "Start a cloud drive backup sign-in, or finish one by session. Show the user the URL and code.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in connectCloudBackupInput) (*mcp.CallToolResult, connectCloudBackupOutput, error) {
		if in.Session != "" {
			st, err := client.FinishCloudConnect(ctx, in.Session, "")
			if err != nil {
				return nil, connectCloudBackupOutput{}, fmt.Errorf("finish cloud sign-in: %w", err)
			}
			return nil, connectCloudBackupOutput{Status: &st}, nil
		}
		if in.Provider != "onedrive" {
			return nil, connectCloudBackupOutput{}, errors.New("only onedrive can start here; client secrets are not accepted over MCP")
		}
		st, err := client.StartCloudConnect(ctx, apiclient.CloudConnectRequest{Provider: in.Provider, Name: in.Name, Folder: in.Folder, ClientID: in.ClientID})
		if err != nil {
			return nil, connectCloudBackupOutput{}, fmt.Errorf("start cloud sign-in: %w", err)
		}
		return nil, connectCloudBackupOutput{Started: &st}, nil
	})
}
