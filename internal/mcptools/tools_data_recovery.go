package mcptools

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type dataRecoveryReportOutput struct {
	// Found is false when no recovery run was ever started.
	Found  bool                       `json:"found"`
	Report *apiclient.RehydrateReport `json:"report,omitempty"`
}

func registerDataRecoveryTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 843707c403d2
	addTool(server, &mcp.Tool{
		Name:        "get_data_recovery_report",
		Description: "Last whole-server data recovery run. outcome lists recovered, not_recovered, no_backup and unknown; unknown is not recovered.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, dataRecoveryReportOutput, error) {
		rep, err := client.GetRehydrateReport(ctx)
		var apiErr *apiclient.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return nil, dataRecoveryReportOutput{}, nil
		}
		if err != nil {
			return nil, dataRecoveryReportOutput{}, fmt.Errorf("get data recovery report: %w", err)
		}
		return nil, dataRecoveryReportOutput{Found: true, Report: &rep}, nil
	})
}
