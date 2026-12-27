package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// dashboardDomain is the HTTPS domain, else the saved dashboard URL's host; an IP is not a domain.
func dashboardDomain(ctx context.Context, c cliCall) (string, error) {
	// ref: dd7f200c7a96
	https, err := c.client.GetHTTPSStatus(ctx)
	if err != nil {
		return "", fmt.Errorf("https status: %w", err)
	}
	host := https.Domain
	if host == "" {
		if u, err := url.Parse(https.DashboardURL); err == nil {
			host = u.Hostname()
		}
	}
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return "", nil
	}
	return host, nil
}

func selftestDomainStep(c cliCall, opts selftestOptions) selftestStep {
	return selftestStep{
		id:  "domain",
		fix: opts.prog + " doctor reachability",
		run: func(ctx context.Context, _ *selftestRun) (string, error) {
			domain, err := dashboardDomain(ctx, c)
			if err != nil {
				return "", err
			}
			if domain == "" {
				return "", selftestSkip{reason: "no dashboard domain is set", fix: opts.prog + " domains base-wildcard"}
			}
			reach, err := c.client.GetReachability(ctx)
			if err != nil {
				return "", fmt.Errorf("reachability: %w", err)
			}
			var problems []string
			for _, p := range reach.Ports {
				if p.External == "unreachable" {
					problems = append(problems, fmt.Sprintf("port %d is not reachable from the internet", p.Port))
				}
			}
			rep, err := c.client.DomainDiagnose(ctx, domain)
			if err != nil {
				return "", fmt.Errorf("check %s: %w", domain, err)
			}
			for _, check := range rep.Checks {
				if check.State == "fail" {
					problems = append(problems, check.Title+" (run "+opts.prog+" domains diagnose "+domain+")")
				}
			}
			if len(problems) > 0 {
				return "", errors.New(domain + ": " + strings.Join(problems, "; "))
			}
			return domain + " passes the reachability and domain checks", nil
		},
	}
}
