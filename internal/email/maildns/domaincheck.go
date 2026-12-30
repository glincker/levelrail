package maildns

import (
	"context"
	"net"
	"strings"
	"time"
)

// DomainCheck is the SPF, DKIM and DMARC verdict for a sending domain.
type DomainCheck struct {
	Domain   string        `json:"domain"`
	Provider string        `json:"provider"`
	Records  []RecordCheck `json:"records"`
	// SPFInclude is the provider's expected SPF include, shown as a hint.
	SPFInclude string `json:"spf_include,omitempty"`
}

var providerSPFInclude = map[string]string{
	"ses":      "amazonses.com",
	"ses_smtp": "amazonses.com",
	"resend":   "amazonses.com",
	"postmark": "spf.mtasv.net",
	"sendgrid": "sendgrid.net",
	"mailgun":  "mailgun.org",
}

var providerDKIMSelectors = map[string][]string{
	"resend":   {"resend"},
	"sendgrid": {"s1", "s2"},
	"mailgun":  {"smtp", "mta", "k1", "krs"},
}

var commonDKIMSelectors = []string{"default", "selector1", "selector2", "google", "k1", "dkim", "mail"}

// DomainOf returns the domain part of an address ("Name <a@b.com>" or "a@b.com").
func DomainOf(from string) string {
	// ref: 10d46460b7eb
	addr := from
	if i := strings.LastIndex(from, "<"); i >= 0 {
		addr = strings.TrimSuffix(from[i+1:], ">")
	}
	if i := strings.LastIndex(addr, "@"); i >= 0 {
		return strings.ToLower(strings.TrimSpace(addr[i+1:]))
	}
	return ""
}

// CheckDomain looks up SPF, DKIM and DMARC for domain and compares them with what provider needs.
func CheckDomain(ctx context.Context, dns DNSLookup, domain string, provider string) DomainCheck {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out := DomainCheck{Domain: domain, Provider: provider, SPFInclude: providerSPFInclude[provider]}
	out.Records = append(out.Records, CheckSPF(ctx, dns, domain, out.SPFInclude), checkDKIM(ctx, dns, domain, provider), CheckDMARC(ctx, dns, domain))
	return out
}

func checkDKIM(ctx context.Context, dns DNSLookup, domain string, provider string) RecordCheck {
	rc := RecordCheck{Type: RecordDKIM, Name: "_domainkey." + domain}
	selectors := append(append([]string{}, providerDKIMSelectors[provider]...), commonDKIMSelectors...)
	for _, sel := range selectors {
		name := sel + "._domainkey." + domain
		if txts, err := dns.LookupTXT(ctx, name); err == nil && len(txts) > 0 {
			rc.Name, rc.Status, rc.Code, rc.Value, rc.Message = name, CheckPass, "dkim_found", truncate(strings.Join(txts, ""), 80), "DKIM key found for selector "+sel+"."
			return rc
		}
		if cname, err := dns.LookupCNAME(ctx, name); err == nil && cname != "" && strings.TrimSuffix(cname, ".") != name {
			rc.Name, rc.Status, rc.Code, rc.Value, rc.Message = name, CheckPass, "dkim_found", cname, "DKIM CNAME found for selector "+sel+"."
			return rc
		}
	}
	for _, sel := range selectors {
		if name := sel + "._domainkey." + domain; DKIMProxied(ctx, dns, name) {
			return ProxiedDKIMCheck(name)
		}
	}
	rc.Status, rc.Code = CheckWarn, "dkim_not_found"
	rc.Message = "No DKIM record found at common selectors. Add the DKIM records your provider shows on its domain verification page."
	return rc
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// SystemDNS is the control plane's own resolver, so the check needs no external service.
type SystemDNS struct{}

// LookupTXT resolves TXT records through the system resolver.
func (SystemDNS) LookupTXT(ctx context.Context, name string) ([]string, error) {
	return net.DefaultResolver.LookupTXT(ctx, name)
}

// LookupCNAME resolves a CNAME through the system resolver.
func (SystemDNS) LookupCNAME(ctx context.Context, name string) (string, error) {
	return net.DefaultResolver.LookupCNAME(ctx, name)
}
