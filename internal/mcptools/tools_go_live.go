package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

type goLiveInput struct {
	Name   string `json:"name" jsonschema:"app name"`
	Domain string `json:"domain" jsonschema:"a domain of the app"`
}

type runGoLiveInput struct {
	Name     string `json:"name" jsonschema:"app name"`
	Domain   string `json:"domain" jsonschema:"a domain of the app"`
	PlanHash string `json:"plan_hash" jsonschema:"from plan_go_live"`
	Confirm  string `json:"confirm" jsonschema:"must equal domain"`
	DNS      string `json:"dns,omitempty" jsonschema:"DNS mode, as for the CLI"`
	Replace  bool   `json:"replace,omitempty" jsonschema:"overwrite conflicting DNS records"`
}

type renewCertificateInput struct {
	Name    string `json:"name" jsonschema:"app name"`
	Domain  string `json:"domain" jsonschema:"a domain of the app"`
	Reason  string `json:"reason,omitempty"`
	Confirm string `json:"confirm" jsonschema:"must equal domain"`
}

func registerGoLiveTools(server *mcp.Server, client *apiclient.Client) {
	// ref: c0a3e51fc0eb
	addTool(server, &mcp.Tool{
		Name:        "get_go_live",
		Description: "Go-live status of one domain: DNS, certificate and HTTP steps.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in goLiveInput) (*mcp.CallToolResult, apiclient.GoLiveResult, error) {
		out, err := client.GetGoLive(ctx, in.Name, in.Domain)
		if err != nil {
			return nil, apiclient.GoLiveResult{}, fmt.Errorf("get go live for %q: %w", in.Domain, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "plan_go_live",
		Description: "Dry run of taking a domain live: the DNS changes and steps, with a plan_hash for run_go_live. Changes nothing.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in goLiveInput) (*mcp.CallToolResult, apiclient.GoLivePlanResponse, error) {
		out, err := client.PlanGoLive(ctx, in.Name, apiclient.GoLivePlanRequest{Domain: in.Domain})
		if err != nil {
			return nil, apiclient.GoLivePlanResponse{}, fmt.Errorf("plan go live for %q: %w", in.Domain, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "run_go_live",
		Description: "Take a domain live: writes DNS records and issues the certificate. Run plan_go_live first and show the user. Needs plan_hash and confirm equal to domain.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in runGoLiveInput) (*mcp.CallToolResult, apiclient.GoLiveResult, error) {
		if err := requireConfirm("run_go_live", "domain", in.Domain, in.Confirm); err != nil {
			return nil, apiclient.GoLiveResult{}, err
		}
		if in.PlanHash == "" {
			return nil, apiclient.GoLiveResult{}, errors.New("run_go_live: plan_hash is required, run plan_go_live first")
		}
		out, err := client.RunGoLive(ctx, in.Name, in.Domain, apiclient.GoLiveRequest{PlanHash: in.PlanHash, DNS: in.DNS, Replace: in.Replace})
		if err != nil {
			return nil, apiclient.GoLiveResult{}, fmt.Errorf("run go live for %q: %w", in.Domain, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "renew_domain_certificate",
		Description: "Force a domain's managed certificate to be issued again. Certificate authorities rate limit this. Needs confirm equal to domain.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in renewCertificateInput) (*mcp.CallToolResult, apiclient.RenewCertificateResource, error) {
		if err := requireConfirm("renew_domain_certificate", "domain", in.Domain, in.Confirm); err != nil {
			return nil, apiclient.RenewCertificateResource{}, err
		}
		out, err := client.RenewDomainCertificate(ctx, in.Name, in.Domain, in.Reason)
		if err != nil {
			return nil, apiclient.RenewCertificateResource{}, fmt.Errorf("renew certificate of %q: %w", in.Domain, err)
		}
		return nil, out, nil
	})
}
