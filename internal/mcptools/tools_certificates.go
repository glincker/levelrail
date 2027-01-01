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
		Description: "TLS certificates: domain, SANs, issuer, validity and status.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []apiclient.CertificateResource, error) {
		certs, err := client.ListCertificates(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list certificates: %w", err)
		}
		return nil, certs, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "get_internal_ca",
		Description: "Built-in CA root certificate: PEM, SHA-256 fingerprint, subject, expiry, hosts it signs.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.InternalCA, error) {
		ca, err := client.GetInternalCA(ctx)
		if err != nil {
			return nil, apiclient.InternalCA{}, fmt.Errorf("get internal CA: %w", err)
		}
		return nil, ca, nil
	})
}
