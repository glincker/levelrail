package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerCertificateTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_certificates",
		Description: "List TLS certificates: domain, SANs, issuer, validity window, status (healthy, expiring_soon, expired).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []apiclient.CertificateResource, error) {
		certs, err := client.ListCertificates(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list certificates: %w", err)
		}
		return nil, certs, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "get_internal_ca",
		Description: "Get the public root certificate of the built-in authority for internal names: PEM, SHA-256 fingerprint, subject, expiry and the hosts it signs.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.InternalCA, error) {
		ca, err := client.GetInternalCA(ctx)
		if err != nil {
			return nil, apiclient.InternalCA{}, fmt.Errorf("get internal CA: %w", err)
		}
		return nil, ca, nil
	})
}
