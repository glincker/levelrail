package mcptools

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type imageHistoryInput struct {
	Name  string `json:"name" jsonschema:"app name"`
	Limit int    `json:"limit,omitempty" jsonschema:"deploys to include; default is the server's"`
}

type domainAPIKeysInput struct {
	Name   string `json:"name" jsonschema:"app name"`
	Domain string `json:"domain" jsonschema:"the app's domain"`
	KeyID  string `json:"key_id,omitempty" jsonschema:"also return this key's daily usage"`
	Days   int    `json:"days,omitempty" jsonschema:"usage days back, default 30"`
}

type domainAPIKeysOutput struct {
	Gate  apiclient.DomainKeyGateResource  `json:"gate"`
	Keys  []apiclient.DomainAPIKeyResource `json:"keys"`
	Usage []apiclient.DomainAPIKeyUsage    `json:"usage,omitempty"`
}

type databaseSchemaInput struct {
	Name   string `json:"name" jsonschema:"database name"`
	Format string `json:"format,omitempty" jsonschema:"markdown (default) or mermaid"`
}

type databaseSchemaOutput struct {
	Document string `json:"document"`
}

const defaultKeyUsageDays = 30

// listFlags returns one app's flags, or every readable app's when app is empty.
func listFlags(ctx context.Context, client *apiclient.Client, app string) ([]apiclient.FeatureFlagResource, error) {
	// ref: 2e8cebb9dfc9
	if app != "" {
		return client.ListFeatureFlags(ctx, app)
	}
	fleet, err := client.FleetFeatureFlags(ctx)
	if err != nil {
		return nil, err
	}
	out := []apiclient.FeatureFlagResource{}
	for _, name := range slices.Sorted(maps.Keys(fleet.Apps)) {
		for _, f := range fleet.Apps[name] {
			f.ServiceName = name
			out = append(out, f)
		}
	}
	return out, nil
}

func registerParityReadTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_app_image_history",
		Description: "Image size of an app's successful deploys, with the change from the one before.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in imageHistoryInput) (*mcp.CallToolResult, apiclient.ImageHistory, error) {
		out, err := client.ImageHistory(ctx, in.Name, in.Limit)
		if err != nil {
			return nil, apiclient.ImageHistory{}, fmt.Errorf("get image history: %w", err)
		}
		if out.Points == nil {
			out.Points = []apiclient.ImageHistoryPoint{}
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_domain_api_keys",
		Description: "A domain's API key requirement and its keys' limits and status. No key material.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in domainAPIKeysInput) (*mcp.CallToolResult, domainAPIKeysOutput, error) {
		gate, err := client.GetDomainKeyGate(ctx, in.Name, in.Domain)
		if err != nil {
			return nil, domainAPIKeysOutput{}, fmt.Errorf("get domain key gate: %w", err)
		}
		keys, err := client.ListDomainAPIKeys(ctx, in.Name, in.Domain)
		if err != nil {
			return nil, domainAPIKeysOutput{}, fmt.Errorf("list domain api keys: %w", err)
		}
		if keys == nil {
			keys = []apiclient.DomainAPIKeyResource{}
		}
		out := domainAPIKeysOutput{Gate: gate, Keys: keys}
		if in.KeyID != "" {
			days := in.Days
			if days <= 0 {
				days = defaultKeyUsageDays
			}
			if out.Usage, err = client.GetDomainAPIKeyUsage(ctx, in.Name, in.Domain, in.KeyID, days); err != nil {
				return nil, domainAPIKeysOutput{}, fmt.Errorf("get domain api key usage: %w", err)
			}
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_database_schema",
		Description: "Tables, columns and foreign keys of one database as markdown or mermaid. No row data.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in databaseSchemaInput) (*mcp.CallToolResult, databaseSchemaOutput, error) {
		format := in.Format
		if format == "" {
			format = "markdown"
		}
		doc, err := client.ExportDatabaseSchema(ctx, in.Name, format)
		if err != nil {
			return nil, databaseSchemaOutput{}, fmt.Errorf("get database schema: %w", err)
		}
		return nil, databaseSchemaOutput{Document: string(doc)}, nil
	})
}
