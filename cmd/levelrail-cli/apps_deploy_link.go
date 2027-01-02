package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// linkedApp and linkedBuild add the dashboard link to a deploy's --json result.
type linkedApp struct {
	apiclient.AppResource
	WebURL string `json:"web_url,omitempty"`
}

type linkedBuild struct {
	apiclient.BuildTriggerResponse
	WebURL string `json:"web_url,omitempty"`
}

// deployLink is the dashboard page of the deploy, or of the app when the server named no deploy.
func deployLink(client *Client, app, deployID string) string {
	// ref: cbf0f60af8cf
	base := client.PublicURL(context.Background())
	if link := apiclient.DeployWebURL(base, deployID); link != "" {
		return link
	}
	return apiclient.AppWebURL(base, app)
}

func printDashboardLink(w io.Writer, link string) {
	if link != "" {
		_, _ = fmt.Fprintf(w, "dashboard: %s\n", link)
	}
}

func printDeployWarning(w io.Writer, warning string) {
	if warning != "" {
		_, _ = fmt.Fprintf(w, "warning: %s\n", warning)
	}
}
