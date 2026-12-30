package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// waitUpDeploy follows the deploy up just started and records its verdict in result.
func waitUpDeploy(ctx context.Context, client *Client, result *upResult, timeout time.Duration, stderr io.Writer, jsonOut bool) error {
	name := result.App
	start := time.Now()
	var logDone chan struct{}
	stopLog := func() {}
	if !jsonOut {
		label := "waiting"
		if result.DeployID != "" {
			var prev time.Duration
			if !result.Created {
				prev = previousBuildDuration(ctx, client, name, result.DeployID)
			}
			label = buildProgressLabel(prev)
			_, _ = fmt.Fprintf(stderr, "build output (deploy %s), then waiting for %q to become healthy:\n", result.DeployID, name)
		} else {
			_, _ = fmt.Fprintf(stderr, "waiting for %q to become healthy\n", name)
		}
		followCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		logDone = make(chan struct{})
		touch, stopTick := startDeployProgress(stderr, label, deployProgressInterval(rawLookupEnv))
		defer stopTick()
		stopLog = cancel
		deployID := result.DeployID
		if deployID == "" {
			deployID = "latest"
		}
		go func() {
			defer close(logDone)
			_ = client.StreamDeployLog(followCtx, name, deployID, func(e apiclient.LogStreamEntry) error {
				touch()
				_, _ = fmt.Fprintln(stderr, stampTrace(safeLogText(e.Line), time.Since(start)))
				return nil
			})
		}()
	}
	wait, werr := client.WaitForDeploy(ctx, name, result.DeployID, apiclient.WaitOptions{Interval: 2 * time.Second, Window: timeout})
	if logDone != nil {
		select {
		case <-logDone:
		case <-time.After(logDrainGrace):
		}
		stopLog()
		<-logDone
	}
	if werr != nil && !errors.Is(werr, context.Canceled) {
		return werr
	}
	result.elapsed = time.Since(start)
	result.DeployID = wait.Deploy.ID
	result.Status = wait.Deploy.Outcome
	if !wait.Done {
		result.Status = "timeout"
	}
	result.Failure, result.Error = wait.Deploy.Failure, wait.Deploy.Error
	if final, err := client.GetApp(ctx, name); err == nil {
		result.URL = publicURL(ctx, client, final)
		if domain := primaryDomain(final); domain != "" && result.Status == apiclient.DeployOutcomeHealthy {
			result.Certificate, result.CertificateKind = domainCertInfo(ctx, client, domain)
			if result.Certificate == certPending {
				result.Certificate = awaitUpCert(ctx, client, domain, result.URL, stderr, jsonOut)
			}
		} else if result.Status == apiclient.DeployOutcomeHealthy && result.URL != "" {
			result.CertificateKind = fallbackCertKind(ctx, client, result.URL)
		}
	}
	return nil
}

// awaitUpCert holds the URL back until it can answer, within the same window as an upload's --wait-url.
func awaitUpCert(ctx context.Context, client *Client, domain, liveURL string, stderr io.Writer, jsonOut bool) string {
	window, err := deployURLWait(rawLookupEnv)
	if err != nil {
		if !jsonOut {
			_, _ = fmt.Fprintf(stderr, "not waiting for the certificate: %v\n", err)
		}
		return certPending
	}
	if !jsonOut {
		_, _ = fmt.Fprintln(stderr, "waiting for the certificate on "+liveURL)
	}
	return waitForDomainCert(ctx, client, domain, window)
}

// upWaitExit maps the waited deploy's verdict to the same exit codes "deploy" uses.
func upWaitExit(status string) int {
	switch status {
	case apiclient.DeployOutcomeHealthy:
		return exitOK
	case "timeout":
		return exitDeployTimeout
	default:
		return exitDeployNotHealthy
	}
}

func printUpWaitVerdict(stderr io.Writer, prog string, result *upResult) {
	_, _ = fmt.Fprintf(stderr, "deploy %s: %s after %s\n", result.DeployID, result.Status, result.elapsed.Round(time.Second))
	if result.Status == apiclient.DeployOutcomeHealthy {
		if note := certNote(prog, result.URL, result.Certificate); note != "" {
			_, _ = fmt.Fprintln(stderr, note)
		}
		if note := internalCANote(result.URL, result.CertificateKind); note != "" {
			_, _ = fmt.Fprintln(stderr, note)
		}
		return
	}
	printUploadFailure(stderr, &deployUploadResult{Failure: result.Failure, Error: result.Error})
	if result.Status == "timeout" {
		_, _ = fmt.Fprintf(stderr, "still running on the server, follow it with: %s\n", followHint(prog, result.App, result.DeployID))
		return
	}
	_, _ = fmt.Fprintf(stderr, "app logs: %s apps logs %s; run \"%s up\" again after pushing a fix\n", prog, result.App, prog)
}

// printUpURL ends the output with the address, the only thing on stdout so a script can capture it.
func printUpURL(stdout, stderr io.Writer, prog string, result *upResult) {
	if result.URL == "" {
		_, _ = fmt.Fprintf(stderr, "%q is running but has no public URL, add one with: %s apps domains add %s DOMAIN\n", result.App, prog, result.App)
		return
	}
	_, _ = fmt.Fprintf(stderr, "%q is live at:\n", result.App)
	_, _ = fmt.Fprintln(stdout, result.URL)
}
