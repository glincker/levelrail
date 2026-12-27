package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// autoHostResult is the output of apps auto-host.
type autoHostResult struct {
	App       string `json:"app"`
	Enabled   bool   `json:"enabled"`
	Hostname  string `json:"hostname,omitempty"`
	URL       string `json:"url,omitempty"`
	Temporary bool   `json:"temporary"`
	// Answering is set only with --wait.
	Answering bool   `json:"answering,omitempty"`
	Next      string `json:"next"`
}

const addressProbeTimeout = 10 * time.Second

// addressAnswers reports whether url serves a response over a trusted connection; replaced in tests.
var addressAnswers = func(ctx context.Context, url string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	resp, err := (&http.Client{Timeout: addressProbeTimeout}).Do(req) //nolint:gosec // the operator's own app address, often private
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	// A gateway status means the proxy has no working app behind the name yet.
	return resp.StatusCode != http.StatusBadGateway && resp.StatusCode != http.StatusServiceUnavailable && resp.StatusCode != http.StatusGatewayTimeout
}

// pollWait calls ok every opts.poll until it succeeds or opts.timeout passes.
func pollWait(ctx context.Context, opts waitOptions, ok func(context.Context) bool) bool {
	ctx, cancel := context.WithTimeout(ctx, opts.timeout)
	defer cancel()
	for {
		if ok(ctx) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(opts.poll):
		}
	}
}

// autoHostURL is the server's link for the temporary address, which knows the ingress port.
func autoHostURL(ctx context.Context, client *Client, app, hostname string) string {
	if res, err := client.GetAppURLs(ctx, app); err == nil {
		for _, a := range res.Addresses {
			if a.URL != "" && (a.Via == "auto_dns" || (a.Kind == "domain" && strings.EqualFold(a.Host, hostname))) {
				return a.URL
			}
		}
	}
	return "https://" + hostname
}

func runAppsAutoHost(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var on, off, wait bool
	var timeout, poll time.Duration
	label := "apps auto-host"
	usage := fmt.Sprintf("Usage:\n  %s %s <app> [--on | --off] [--wait] [flags]\n\nShow or change the app's temporary address (an automatic hostname and its certificate). Off saves certificate budget; the app is then reachable only on domains you add.\n\nFlags:\n  --on        give the app a temporary address (the default)\n  --off       remove the temporary address and its certificate\n  --wait      poll until the temporary address answers, non-zero exit on timeout\n  --timeout   how long --wait polls (default: runtime setting domains.wait_timeout)\n  --poll      how often --wait polls (default: runtime setting domains.wait_poll)\n%s", prog, label, commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&on, "on", false, "give the app a temporary address")
		fs.BoolVar(&off, "off", false, "remove the temporary address and its certificate")
		fs.BoolVar(&wait, "wait", false, "poll until the temporary address answers")
		fs.DurationVar(&timeout, "timeout", 0, "how long --wait polls")
		fs.DurationVar(&poll, "poll", 0, "how often --wait polls")
	})
	if !ok {
		return code
	}
	app, ok := requireOneArg(c.fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	if off && (on || wait) {
		_, _ = fmt.Fprintf(stderr, "%s %s: --off cannot be combined with --on or --wait\n", prog, label)
		return exitUsage
	}
	ctx := context.Background()
	var st apiclient.AutoHost
	var err error
	if on || off {
		st, err = c.client.SetAutoHost(ctx, app, on)
	} else {
		st, err = c.client.GetAutoHost(ctx, app)
	}
	if err != nil {
		return c.fail(fmt.Errorf("auto-host for %q: %w", app, err))
	}
	res := autoHostResult{App: app, Enabled: st.Enabled, Hostname: st.Hostname, Temporary: st.Enabled && st.Hostname != ""}
	switch {
	case !st.Enabled:
		res.Next = fmt.Sprintf("turn it back on with %s apps auto-host %s --on", prog, app)
	case st.Hostname == "":
		res.Next = fmt.Sprintf("add your own domain with %s apps domains add %s <domain>", prog, app)
	default:
		res.URL = autoHostURL(ctx, c.client, app, st.Hostname)
		res.Next = fmt.Sprintf("use your own domain with %s apps domains add %s <domain>, or remove this one with %s apps auto-host %s --off", prog, app, prog, app)
	}
	if wait {
		if res.URL == "" {
			return c.fail(errors.New(app + " has no temporary address to wait for, " + res.Next))
		}
		opts := resolveWaitOptions(ctx, c.client, prog, timeout, poll)
		res.Answering = pollWait(ctx, opts, func(ctx context.Context) bool { return addressAnswers(ctx, res.URL) })
		if !res.Answering {
			res.Next = fmt.Sprintf("check why with %s apps urls %s", prog, app)
		}
	}
	code = c.render(res, func() {
		switch {
		case !res.Enabled:
			_, _ = fmt.Fprintf(stdout, "%s: automatic hostname off, no certificate is ordered for it\n", app)
		case res.URL == "":
			_, _ = fmt.Fprintf(stdout, "%s: automatic hostname on (none can be formed on this server)\n", app)
		default:
			state := ""
			if wait {
				state = ", not answering yet"
				if res.Answering {
					state = ", answering"
				}
			}
			_, _ = fmt.Fprintf(stdout, "%s: automatic hostname on (%s)\ntemporary address: %s%s\n", app, res.Hostname, res.URL, state)
		}
		_, _ = fmt.Fprintln(stdout, "next: "+res.Next)
	})
	if code == exitOK && wait && !res.Answering {
		return exitNotLive
	}
	return code
}
