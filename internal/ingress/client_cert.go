package ingress

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Limits of one domain's client CA bundle.
const (
	maxClientCABytes = 64 << 10
	maxClientCACerts = 8
)

// ClientCA is a checked bundle of public CA certificates.
type ClientCA struct {
	// DER holds each certificate base64 encoded, the form Caddy takes.
	DER      []string
	Subjects []string
	// NotAfter is when the first certificate of the bundle expires.
	NotAfter time.Time
	// PEM is the parsed certificates re-encoded, without any surrounding input.
	PEM string
}

// ParseClientCA accepts PEM CA certificates and nothing else. Its errors
// never quote the input.
func ParseClientCA(bundle string) (ClientCA, error) {
	// ref: bf81e6984ca4
	var out ClientCA
	if len(bundle) > maxClientCABytes {
		return out, errors.New("the CA bundle is larger than 64 KiB")
	}
	if strings.Contains(bundle, "PRIVATE KEY") {
		return out, errors.New("the bundle contains a private key; send only the CA certificate and keep the key to yourself")
	}
	rest := []byte(bundle)
	for {
		block, next := pem.Decode(rest)
		if block == nil {
			break
		}
		rest = next
		if block.Type != "CERTIFICATE" {
			return ClientCA{}, errors.New("every PEM block must be a certificate")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return ClientCA{}, errors.New("a certificate in the bundle cannot be read")
		}
		if !cert.BasicConstraintsValid || !cert.IsCA {
			return ClientCA{}, fmt.Errorf("%q is not a CA certificate", cert.Subject.String())
		}
		if len(out.DER) == maxClientCACerts {
			return ClientCA{}, fmt.Errorf("the bundle holds more than %d certificates", maxClientCACerts)
		}
		out.DER = append(out.DER, base64.StdEncoding.EncodeToString(cert.Raw))
		out.PEM += string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}))
		out.Subjects = append(out.Subjects, cert.Subject.String())
		if out.NotAfter.IsZero() || cert.NotAfter.Before(out.NotAfter) {
			out.NotAfter = cert.NotAfter
		}
	}
	if len(out.DER) == 0 || strings.TrimSpace(string(rest)) != "" {
		return ClientCA{}, errors.New("send one or more PEM CA certificates and nothing else")
	}
	return out, nil
}

// applyClientCerts enforces opts.ClientCerts on a finished config. The TLS
// listener asks for the certificate, and no listener without TLS serves a
// protected host.
func applyClientCerts(cfg *Config, opts RoutesOptions, servesTLS bool) {
	if len(opts.ClientCerts) == 0 {
		return
	}
	var protected, refused []string
	for host, ca := range opts.ClientCerts {
		if !hostMatcherSafe(host) {
			continue
		}
		protected = append(protected, strings.ToLower(host))
		if len(ca) == 0 {
			refused = append(refused, strings.ToLower(host))
		}
	}
	if len(protected) == 0 {
		return
	}
	slices.Sort(protected)
	slices.Sort(refused)

	for name, srv := range cfg.Apps.HTTP.Servers {
		deny := refused
		if name == opts.ServerName {
			if !servesTLS {
				deny = protected
			}
		} else if opts.PlainHTTP {
			deny = protected
		}
		if len(deny) > 0 {
			srv.Routes = append([]Route{{
				Match:  []Matcher{{Host: deny}},
				Handle: []any{StaticResponseHandler{Handler: "static_response", StatusCode: 403}},
			}}, srv.Routes...)
		}
	}
	if !servesTLS {
		return
	}
	server := cfg.Apps.HTTP.Servers[opts.ServerName]
	server.TLSConnectionPolicies = clientCertPolicies(server.TLSConnectionPolicies, protected, opts.ClientCerts)
	disableALPNChallenge(cfg.Apps.TLS, protected)
}

// clientCertPolicies puts one policy per protected host ahead of the rest,
// keeping the TLS settings the host had. The first matching policy wins.
func clientCertPolicies(base []TLSConnectionPolicy, hosts []string, cas map[string][]string) []TLSConnectionPolicy {
	if !slices.ContainsFunc(base, func(p TLSConnectionPolicy) bool { return p.Match == nil }) {
		base = append(base, TLSConnectionPolicy{})
	}
	lower := make(map[string][]string, len(cas))
	for host, ca := range cas {
		lower[strings.ToLower(host)] = ca
	}
	var out []TLSConnectionPolicy
	for _, host := range hosts {
		if len(lower[host]) == 0 {
			continue
		}
		p := base[slices.IndexFunc(base, func(p TLSConnectionPolicy) bool { return policyCovers(p, host) })]
		p.Match = &TLSPolicyMatch{SNI: []string{host}}
		p.ClientAuthentication = &TLSClientAuth{
			CA:   &TLSInlineCA{Provider: "inline", TrustedCACerts: lower[host]},
			Mode: "require_and_verify",
		}
		out = append(out, p)
	}
	return append(out, base...)
}

func policyCovers(p TLSConnectionPolicy, host string) bool {
	if p.Match == nil {
		return true
	}
	_, parent, _ := strings.Cut(host, ".")
	return slices.ContainsFunc(p.Match.SNI, func(s string) bool {
		return strings.EqualFold(s, host) || strings.EqualFold(s, "*."+parent)
	})
}

// disableALPNChallenge turns TLS-ALPN-01 off for protected hosts: the
// authority's validator has no client certificate, so its handshake would be
// refused. HTTP-01 (not on inherited sockets) and DNS-01 keep renewing them.
func disableALPNChallenge(app *TLSApp, hosts []string) {
	if app == nil || app.Automation == nil {
		return
	}
	var out []AutomationPolicy
	for _, p := range app.Automation.Policies {
		var match, rest []string
		for _, s := range p.Subjects {
			if slices.Contains(hosts, strings.ToLower(s)) {
				match = append(match, s)
			} else {
				rest = append(rest, s)
			}
		}
		if len(match) == 0 || !slices.ContainsFunc(p.Issuers, func(i any) bool { _, ok := i.(ACMEIssuer); return ok }) {
			out = append(out, p)
			continue
		}
		if len(rest) > 0 {
			keep := p
			keep.Subjects = rest
			out = append(out, keep)
		}
		p.Subjects = match
		p.Issuers = slices.Clone(p.Issuers)
		for i, issuer := range p.Issuers {
			acme, ok := issuer.(ACMEIssuer)
			if !ok {
				continue
			}
			var challenges ChallengesConfig
			if acme.Challenges != nil {
				challenges = *acme.Challenges
			}
			challenges.TLSALPN = &TLSALPNChallengeConfig{Disabled: true}
			acme.Challenges = &challenges
			p.Issuers[i] = acme
		}
		out = append(out, p)
	}
	app.Automation.Policies = out
}
