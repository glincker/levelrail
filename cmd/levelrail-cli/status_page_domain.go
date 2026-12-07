package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func statusDomainSubs() map[string]apiCmd {
	// ref: 886f1a70ce18
	return map[string]apiCmd{"check": statusDomainCheckCommand(), "dns": statusDomainDNSCommand(), "renew": statusDomainRenewCommand()}
}

func statusDomainCheckCommand() apiCmd {
	var refresh bool
	return apiCmd{label: "status-page domain check", usage: statusPageUsage,
		setup: func(fs *flag.FlagSet) {
			fs.BoolVar(&refresh, "refresh", false, "ask DNS again instead of using the cached answer")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			d, err := c.StatusPageDomain(ctx, refresh)
			return d, func(w io.Writer) { printStatusDomain(w, d) }, err
		}}
}

func statusDomainDNSCommand() apiCmd {
	var confirm, replace bool
	return apiCmd{label: "status-page domain dns", usage: statusPageUsage,
		setup: func(fs *flag.FlagSet) {
			fs.BoolVar(&confirm, "confirm", false, "write the record through the connected DNS provider (default: preview only)")
			fs.BoolVar(&replace, "replace", false, "overwrite a different record on the same name")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			res, err := c.StatusPageDomainDNS(ctx, confirm, replace)
			return res, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "%s: %s\n%s\n", res.Domain, res.DNS, orDash(res.Message))
				if res.Record != nil {
					_, _ = fmt.Fprintf(w, "record: %s %s -> %s\n", res.Record.Type, res.Record.Name, res.Record.Value)
				}
				if !confirm {
					_, _ = fmt.Fprintln(w, "nothing was changed; pass --confirm to write the record")
				}
			}, err
		}}
}

func statusDomainRenewCommand() apiCmd {
	var reason string
	return apiCmd{label: "status-page domain renew", usage: statusPageUsage,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&reason, "reason", "", "why the renewal is forced (kept in the log)")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			res, err := c.RenewStatusPageCertificate(ctx, reason)
			return res, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "%s: %s\n", res.Domain, res.Status)
				if res.PreviousError != "" {
					_, _ = fmt.Fprintf(w, "previous error: %s\n%s\n", res.PreviousError, res.Explanation)
				}
			}, err
		}}
}

func printStatusDomain(w io.Writer, d apiclient.StatusPageDomain) {
	_, _ = fmt.Fprintf(w, "host: %s\nready: %t\nroute: %s\n", orDash(d.Host), d.Ready, d.Route.State)
	if d.Route.Message != "" {
		_, _ = fmt.Fprintf(w, "  %s\n", d.Route.Message)
	}
	if n := d.DNS; n != nil {
		_, _ = fmt.Fprintf(w, "dns: %s %s\n", n.Status, strings.Join(n.Resolved, ", "))
		if n.Record != nil {
			_, _ = fmt.Fprintf(w, "  record: %s %s -> %s\n", n.Record.Type, n.Record.Name, n.Record.Value)
		}
		if n.WildcardCovered {
			_, _ = fmt.Fprintf(w, "  covered by the wildcard record %s\n", n.WildcardName)
		}
		if n.Provider != "" {
			_, _ = fmt.Fprintf(w, "  provider: %s (zone %s)\n", n.Provider, n.Zone)
		}
		if n.Message != "" {
			_, _ = fmt.Fprintf(w, "  %s\n", n.Message)
		}
	}
	if t := d.TLS; t != nil {
		_, _ = fmt.Fprintf(w, "certificate: %s %s\n", t.State, t.Issuer)
		if t.NotAfter != nil {
			_, _ = fmt.Fprintf(w, "  expires: %s\n", t.NotAfter.Format("2006-01-02"))
		}
		if t.Error != "" {
			_, _ = fmt.Fprintf(w, "  error: %s\n  %s\n", t.Error, t.Explanation)
		}
		if t.Wildcard != nil {
			_, _ = fmt.Fprintf(w, "  wildcard %s: %s\n", t.Wildcard.Domain, t.Wildcard.Note)
		}
	}
	if h := d.HTTP; h != nil {
		_, _ = fmt.Fprintf(w, "https: %s %s\n", h.State, h.Message)
	}
}
