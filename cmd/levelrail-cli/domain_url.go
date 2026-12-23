package main

import (
	"context"
	"strconv"

	"github.com/glincker/levelrail/internal/apiclient"
)

// domainURL mirrors the dashboard's domainUrl so both print the same link.
func domainURL(domain string, s apiclient.IngressSettingsResource) string {
	// ref: 35306d23d1fb
	port := s.PublicHTTPSPort
	if port == 0 {
		if s.TLSTerminatedUpstream {
			port = 443
		} else {
			port = s.IngressHTTPSPort
		}
	}
	if port == 0 || port == 443 {
		return "https://" + domain
	}
	return "https://" + domain + ":" + strconv.Itoa(port)
}

// domainURLBuilder reads the ingress ports once; a token that cannot read them gets plain https links.
func domainURLBuilder(ctx context.Context, client *apiclient.Client) func(string) string {
	settings, err := client.GetIngressSettings(ctx)
	if err != nil {
		settings = apiclient.IngressSettingsResource{}
	}
	return func(domain string) string { return domainURL(domain, settings) }
}
