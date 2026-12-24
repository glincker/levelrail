package mcptools

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultTemplatesPage = 50
	maxTemplatesPage     = 200
)

type listTemplatesInput struct {
	Query    string `json:"query,omitempty"`
	Category string `json:"category,omitempty"`
	Tag      string `json:"tag,omitempty"`
	Limit    int    `json:"limit,omitempty" jsonschema:"default 50, max 200"`
	Offset   int    `json:"offset,omitempty"`
}

type listTemplatesOutput struct {
	Templates  []apiclient.ServiceTemplateListItem `json:"templates"`
	Total      int                                 `json:"total"`
	NextOffset int                                 `json:"next_offset,omitempty"`
}

// pageTemplates applies the filters the API lacks, then cuts one page.
func pageTemplates(all []apiclient.ServiceTemplateListItem, in listTemplatesInput) listTemplatesOutput {
	q := strings.ToLower(strings.TrimSpace(in.Query))
	matched := []apiclient.ServiceTemplateListItem{}
	for _, t := range all {
		if in.Category != "" && !strings.EqualFold(t.Category, in.Category) {
			continue
		}
		text := strings.ToLower(strings.Join(append([]string{t.ID, t.Name, t.Slogan, t.Description}, t.Tags...), "\n"))
		if strings.Contains(text, q) {
			matched = append(matched, t)
		}
	}
	limit := in.Limit
	if limit <= 0 {
		limit = defaultTemplatesPage
	}
	start := min(max(in.Offset, 0), len(matched))
	end := min(start+min(limit, maxTemplatesPage), len(matched))
	out := listTemplatesOutput{Templates: matched[start:end], Total: len(matched)}
	if end < len(matched) {
		out.NextOffset = end
	}
	return out
}

func registerServiceTemplateTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_service_templates",
		Description: "Search service templates, 50 per page.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listTemplatesInput) (*mcp.CallToolResult, listTemplatesOutput, error) {
		templates, err := client.ListServiceTemplatesFiltered(ctx, apiclient.TemplateListFilter{Tag: in.Tag})
		if err != nil {
			return nil, listTemplatesOutput{}, fmt.Errorf("list service templates: %w", err)
		}
		return nil, pageTemplates(templates, in), nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_service_template",
		Description: "One service template with its compose.yaml, for deploy_compose.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in serviceTemplateIDInput) (*mcp.CallToolResult, apiclient.ServiceTemplateDetail, error) {
		template, err := client.GetServiceTemplate(ctx, in.ID)
		if err != nil {
			return nil, apiclient.ServiceTemplateDetail{}, fmt.Errorf("get service template %q: %w", in.ID, err)
		}
		return nil, template, nil
	})
}

type serviceTemplateIDInput struct {
	ID string `json:"id" jsonschema:"from list_service_templates"`
}
