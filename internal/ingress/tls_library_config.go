package ingress

import (
	"slices"
	"sort"
	"strings"
)

// applyTLSLibrary loads every library certificate, pins hosts where loaded
// certificates would compete, and stops automatic issuance for covered hosts.
func applyTLSLibrary(cfg *Config, server *Server, opts RoutesOptions, allHosts []string) {
	// ref: 779148888d60
	if len(opts.TLSLibrary) == 0 || cfg.Apps.TLS == nil {
		return
	}
	plan := planTLSLibrary(allHosts, opts.TLSCertificates, opts.TLSLibrary)
	var pairs []CertKeyPEMPair
	if existing, ok := cfg.Apps.TLS.Certificates["load_pem"].([]CertKeyPEMPair); ok {
		pairs = existing
	}
	for _, c := range opts.TLSLibrary {
		pairs = append(pairs, CertKeyPEMPair{CertificatePEM: c.CertPEM, KeyPEM: c.KeyPEM, Tags: []string{c.Tag()}})
	}
	cfg.Apps.TLS.Certificates = CertificatesConfig{"load_pem": pairs}
	cfg.Apps.TLS.DisableOCSPStapling = !opts.TLSLibraryOCSPStapling

	if len(plan.pinned) > 0 {
		catchAll := server.TLSConnectionPolicies
		if len(catchAll) == 0 {
			// Without an explicit catch-all, hosts outside the SNI lists would get no policy.
			catchAll = []TLSConnectionPolicy{{}}
		}
		server.TLSConnectionPolicies = append(sniPolicies(plan.pinned, catchAll[0]), catchAll...)
	}

	covered := make([]string, 0, len(plan.assigned))
	for h := range plan.assigned {
		covered = append(covered, h)
	}
	sort.Strings(covered)
	if opts.TLSLibrarySkipACME {
		if len(covered) > 0 {
			if server.AutomaticHTTPS == nil {
				server.AutomaticHTTPS = &AutoHTTPSConfig{}
			}
			server.AutomaticHTTPS.SkipCerts = covered
		}
		prune := append(slices.Clone(covered), coveredWildcardSubjects(cfg.Apps.TLS, opts.TLSLibrary)...)
		if len(prune) > 0 {
			pruneAutomationSubjects(cfg.Apps.TLS, prune)
		}
	}
	cfg.libraryServed = plan.assigned
}

// coveredWildcardSubjects finds wildcard subjects, such as the preview one, that
// a library certificate names exactly, so they are not ordered either.
func coveredWildcardSubjects(app *TLSApp, lib []LibraryCert) []string {
	if app.Automation == nil {
		return nil
	}
	var out []string
	for _, p := range app.Automation.Policies {
		for _, s := range p.Subjects {
			if strings.HasPrefix(s, "*.") && slices.ContainsFunc(lib, func(c LibraryCert) bool { return bestCover(c.SANs, s) == coverExact }) {
				out = append(out, s)
			}
		}
	}
	return out
}

// pruneAutomationSubjects drops covered hosts from every policy; a policy left
// with no subjects is removed, since an empty list would make it a catch-all.
func pruneAutomationSubjects(app *TLSApp, covered []string) {
	if app.Automation == nil {
		return
	}
	skip := make(map[string]bool, len(covered))
	for _, h := range covered {
		skip[strings.ToLower(h)] = true
	}
	kept := app.Automation.Policies[:0:0]
	for _, p := range app.Automation.Policies {
		if len(p.Subjects) == 0 {
			kept = append(kept, p)
			continue
		}
		p.Subjects = slices.DeleteFunc(slices.Clone(p.Subjects), func(s string) bool { return skip[strings.ToLower(s)] })
		if len(p.Subjects) > 0 {
			kept = append(kept, p)
		}
	}
	app.Automation.Policies = kept
}

// LibraryServed returns each host a library certificate serves in cfg, with its
// chain, sorted by host, so status reads can report the served certificate.
func (c *Config) LibraryServed() []TLSCertificateOverride {
	if c == nil || len(c.libraryServed) == 0 {
		return nil
	}
	out := make([]TLSCertificateOverride, 0, len(c.libraryServed))
	for h, lc := range c.libraryServed {
		out = append(out, TLSCertificateOverride{Host: h, CertPEM: lc.CertPEM})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out
}
