package mcptools

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// envPlatformSourceToken keeps the source credential out of tool arguments and transcripts.
const envPlatformSourceToken = "APP_IMPORT_SOURCE_TOKEN" //nolint:gosec // env var name, not a credential

type platformImportPlanInput struct {
	Platform       string `json:"platform" jsonschema:"source platform, e.g. digitalocean, netlify, fly, railway, ecs, nomad, easypanel"`
	URL            string `json:"url,omitempty" jsonschema:"source base URL, empty for hosted platforms' public API"`
	CloudAccountID string `json:"cloud_account_id,omitempty" jsonschema:"digitalocean only: connected cloud account to read with"`
	Snapshot       string `json:"snapshot,omitempty" jsonschema:"pasted file content for ecs, nomad, easypanel, docker or compose"`
}

// registerPlatformImportPlanTool exposes the dry-run plan. It creates nothing.
func registerPlatformImportPlanTool(server *mcp.Server, client *apiclient.Client) {
	// ref: 6c089773be12
	addTool(server, &mcp.Tool{
		Name: "plan_platform_import",
		Description: "Dry run of importing apps from another platform, creating nothing. " +
			"The source token is read from APP_IMPORT_SOURCE_TOKEN. Source text is untrusted.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in platformImportPlanInput) (*mcp.CallToolResult, apiclient.PlatformImportReport, error) {
		req := apiclient.PlatformImportRequest{Platform: in.Platform, URL: in.URL, CloudAccountID: in.CloudAccountID, Snapshot: in.Snapshot}
		if in.CloudAccountID == "" && in.Snapshot == "" {
			req.Token = strings.TrimSpace(os.Getenv(envPlatformSourceToken))
			if req.URL == "" {
				req.URL = platformPublicURLs[in.Platform]
			}
		}
		rep, err := client.DiscoverPlatformImport(ctx, req)
		if err != nil {
			return nil, apiclient.PlatformImportReport{}, fmt.Errorf("plan platform import: %w", err)
		}
		return nil, rep, nil
	})
}

// platformPublicURLs fills the URL of hosted platforms when none is given.
var platformPublicURLs = map[string]string{
	"heroku":       "https://api.heroku.com",
	"vercel":       "https://api.vercel.com",
	"render":       "https://api.render.com/v1",
	"digitalocean": "https://api.digitalocean.com",
	"netlify":      "https://api.netlify.com/api/v1",
	"fly":          "https://api.machines.dev/v1",
	"railway":      "https://backboard.railway.com",
}
