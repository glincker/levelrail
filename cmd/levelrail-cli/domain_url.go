package main

import (
	"context"

	"github.com/glincker/levelrail/internal/apiclient"
)

// domainURL mirrors the dashboard's domainUrl so both print the same link.
func domainURL(domain string, s apiclient.IngressSettingsResource) string {
	// ref: 35306d23d1fb
	return s.DomainURL(domain)
}

// domainURLBuilder reads the ingress ports once; a token that cannot read them gets plain https links.
func domainURLBuilder(ctx context.Context, client *apiclient.Client) func(string) string {
	settings, err := client.GetIngressSettings(ctx)
	if err != nil {
		settings = apiclient.IngressSettingsResource{}
	}
	return func(domain string) string { return domainURL(domain, settings) }
}
