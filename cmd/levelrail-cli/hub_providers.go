package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// hubProviders maps a provider id to its command runner; new provider hubs register here.
var hubProviders = map[string]func(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int{
	"aws":          runAWS,
	"cloudflare":   runCloudflare,
	"digitalocean": runDigitalOcean,
	"hetzner":      runHetzner,
}

func runHubList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 32fa610be931
	cmd := apiCmd{label: "hub list", usage: hubUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			out, err := c.ListHubs(ctx)
			return out, func(w io.Writer) { printProviderHubs(w, out) }, err
		}}
	return runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
}

func runHubGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	cmd := apiCmd{label: "hub get", usage: hubUsage, args: 1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			out, err := c.GetProviderHub(ctx, pos[0])
			return out, func(w io.Writer) { printProviderHubs(w, apiclient.ProviderHubList{Hubs: []apiclient.ProviderHub{out}}) }, err
		}}
	return runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
}

func printProviderHubs(w io.Writer, l apiclient.ProviderHubList) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "HUB\tSTATUS\tCHECKED\tFEATURES")
	for _, h := range l.Hubs {
		checked, feats := "-", "-"
		if h.CheckedAt != nil {
			checked = h.CheckedAt.Format(time.RFC3339)
		}
		if len(h.Features) > 0 {
			feats = strings.Join(h.Features, ",")
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", h.ID, h.Status, checked, feats)
	}
	_ = tw.Flush()
}
