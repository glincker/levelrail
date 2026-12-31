package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// requestCreateCert asks for a real certificate for each domain of a just created app,
// through the same call "domains cert" makes.
func requestCreateCert(ctx context.Context, client *Client, app string, domains []string, stderr io.Writer, jsonOut bool) error {
	// ref: a1deb7636518
	for _, d := range domains {
		domain := strings.ToLower(d)
		st, err := client.GetCertificate(ctx, domain, apiclient.GetCertRequest{})
		if err != nil {
			return fmt.Errorf("app %q was created but requesting a certificate for %q failed: %w (retry with \"domains cert %s\")", app, domain, err, domain)
		}
		if !jsonOut {
			_, _ = fmt.Fprintf(stderr, "certificate for %s: %s (follow it with \"domains cert %s --wait\")\n", domain, st.State, domain)
		}
	}
	return nil
}

// waitCreatedApp follows a new app's first deploy, then its certificate with --https, and prints the URL.
// An empty deployID waits for the first attempt to appear. Machine output is the deploy result only.
func waitCreatedApp(ctx context.Context, w *deployWaiter, created appResource, deployID string, https bool, certWindow time.Duration) int {
	if w.human() {
		_, _ = fmt.Fprintf(w.stderr, "app %q created, waiting for its first deploy\n", created.Name)
	}
	if w.timeout <= 0 {
		w.timeout = durationFromEnv(w.lookupEnv, applyWaitTimeoutEnv, applyWaitTimeoutDefault)
	}
	var code int
	if deployID == "" {
		code = w.waitNewer("")
	} else {
		code = w.wait(deployID)
	}
	if code == exitDeployTimeout {
		return exitDeployNotHealthy
	}
	if code != exitOK {
		return code
	}
	app, err := w.client.GetApp(ctx, created.Name)
	if err != nil {
		_, _ = fmt.Fprintf(w.stderr, "app %q is healthy, but reading its URL failed: %v\n", created.Name, err)
		return exitNetwork
	}
	url := publicURL(ctx, w.client, app)
	if url == "" && created.AutoDomain != "" {
		url = "https://" + created.AutoDomain
	}
	if https && len(app.Domains) > 0 {
		state := waitForDomainCert(ctx, w.client, strings.ToLower(app.Domains[0]), certWindow)
		if note := certNote(w.prog, url, state); note != "" {
			_, _ = fmt.Fprintln(w.stderr, note)
		}
	}
	if url != "" && w.human() {
		_, _ = fmt.Fprintf(w.stdout, "url: %s\n", url)
		printSelfSignedNote(ctx, w.client, w.stdout, app.FallbackURL)
	}
	return exitOK
}
