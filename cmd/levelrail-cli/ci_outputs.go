package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/glincker/levelrail/internal/apiclient"
)

// writeCIOutputs hands a waited deploy to the next GitHub Actions step. Only ids, outcome, URL and
// the failure cause are written: never log excerpts, env values or tokens.
func writeCIOutputs(client *Client, r deploysWaitResult, stderr io.Writer, lookupEnv func(string) (string, bool)) {
	// ref: 33e3228f9274
	outputPath, _ := lookupEnv("GITHUB_OUTPUT")
	summaryPath, _ := lookupEnv("GITHUB_STEP_SUMMARY")
	if outputPath == "" && summaryPath == "" {
		return
	}
	url := ""
	if r.Status == apiclient.DeployOutcomeHealthy {
		url = r.Deploy.DeployURL
		if app, err := client.GetApp(context.Background(), r.App); err == nil && len(app.Domains) > 0 {
			url = domainURLBuilder(context.Background(), client)(app.Domains[0])
		}
	}

	outputs := fmt.Sprintf("deploy_id=%s\noutcome=%s\n", oneLine(r.DeployID, 0), oneLine(r.Status, 0))
	summary := fmt.Sprintf("### Deploy of %s: %s\n\n", oneLine(r.App, 0), oneLine(r.Status, 0))
	if r.DeployID != "" {
		summary += fmt.Sprintf("- Deploy: `%s`\n", oneLine(r.DeployID, 0))
	}
	if url != "" {
		outputs += fmt.Sprintf("url=%s\n", oneLine(url, 0))
		summary += fmt.Sprintf("- URL: %s\n", oneLine(url, 0))
	}
	if r.Status != apiclient.DeployOutcomeHealthy {
		reason := r.Deploy.OutcomeReason
		if r.Failure != nil {
			reason = r.Failure.Code + ": " + r.Failure.Cause
		}
		if reason != "" {
			summary += fmt.Sprintf("- Reason: %s\n", oneLine(safeLogText(reason), 0))
		}
	}
	appendCIFile(outputPath, outputs, stderr)
	appendCIFile(summaryPath, summary, stderr)
}

func appendCIFile(path, text string, stderr io.Writer) {
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the runner names this file
	if err == nil {
		_, err = f.WriteString(text)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "could not write the CI result file: %v\n", err)
	}
}
