package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// installProbeTimeoutEnv bounds one request to an installed app's address.
const (
	installProbeTimeoutEnv     = "LEVELRAIL_URL_PROBE_TIMEOUT"
	installProbeTimeoutDefault = 10 * time.Second
)

// installProbeTransport is nil for the default transport.
var installProbeTransport http.RoundTripper

type installURL struct {
	App       string `json:"app"`
	URL       string `json:"url"`
	Answering bool   `json:"answering"`
}

// installURLs are the addresses printServiceAddresses shows for running services.
func installURLs(services []apiclient.AppResource, waited []appWaitResult) []installURL {
	// ref: 3d8b2f2bcb17
	running := map[string]bool{}
	for _, r := range waited {
		running[r.App] = r.State == waitStateRunning
	}
	out := []installURL{}
	for _, s := range services {
		if !running[s.Name] {
			continue
		}
		for _, d := range s.Domains {
			out = append(out, installURL{App: s.Name, URL: "https://" + d})
		}
	}
	return out
}

// urlAnswers is true for any reply below 500: a login page or redirect counts, a gateway error does not.
func urlAnswers(ctx context.Context, client *http.Client, url string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode < http.StatusInternalServerError
}

// probeInstallURLs retries each address until it answers or ctx ends, at least once each.
func probeInstallURLs(ctx context.Context, urls []installURL, interval, attempt time.Duration) {
	client := &http.Client{
		Transport:     installProbeTransport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	var wg sync.WaitGroup
	for i := range urls {
		wg.Add(1)
		go func(u *installURL) {
			defer wg.Done()
			for {
				// The first try must happen even when the service wait used the whole limit.
				try, cancel := context.WithTimeout(context.WithoutCancel(ctx), attempt)
				u.Answering = urlAnswers(try, client, u.URL)
				cancel()
				if u.Answering || planPollSleep(ctx, interval) != nil {
					return
				}
			}
		}(&urls[i])
	}
	wg.Wait()
}

func printInstallURLs(w io.Writer, prog string, urls []installURL) {
	for _, u := range urls {
		if u.Answering {
			_, _ = fmt.Fprintf(w, "%s: answering\n", u.URL)
			continue
		}
		_, _ = fmt.Fprintf(w, "%s: not yet, check: %s apps logs %s\n", u.URL, prog, u.App)
	}
}

// renderTemplateWait is renderStackWait plus a probe of every printed address; the probe never changes the exit code.
func renderTemplateWait(cmd composeCmd, prog string, wf *stackWaitFlags, res apiclient.ComposeStackDeploy, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), human func()) int {
	names := make([]string, len(res.Services))
	for i, s := range res.Services {
		names[i] = s.Name
	}
	limit := *wf.timeout
	if limit <= 0 {
		limit = durationFromEnv(lookupEnv, applyWaitTimeoutEnv, applyWaitTimeoutDefault)
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	if !cmd.json {
		_, _ = fmt.Fprintf(stderr, "waiting for %d service(s)\n", len(names))
	}
	waited := waitForStack(cmd.client, wf, names, lookupEnv)
	urls := installURLs(res.Services, waited)
	probeInstallURLs(ctx, urls,
		durationFromEnv(lookupEnv, applyWaitIntervalEnv, applyWaitIntervalDefault),
		durationFromEnv(lookupEnv, installProbeTimeoutEnv, installProbeTimeoutDefault))
	out := struct {
		Result any             `json:"result"`
		Wait   []appWaitResult `json:"wait"`
		URLs   []installURL    `json:"urls"`
	}{res, waited, urls}
	call := cliCall{client: cmd.client, jsonOut: cmd.json, of: cmd.of, stdout: stdout, stderr: stderr}
	rc := call.render(out, func() {
		human()
		printWaitResults(stdout, waited)
		printStackNextSteps(stdout, prog, waited)
		printInstallURLs(stdout, prog, urls)
	})
	if rc != exitOK {
		return rc
	}
	for _, r := range waited {
		if r.State != waitStateRunning {
			return exitDeployFailed
		}
	}
	return exitOK
}
