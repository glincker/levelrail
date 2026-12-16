package ingress

import "strings"

// internalIssuerHosts moves hosts to the internal issuer, so no public CA order is ever placed for them.
func internalIssuerHosts(app *TLSApp, hosts []string) {
	// ref: 7ce3ed315bb9
	if app == nil || app.Automation == nil || len(hosts) == 0 {
		return
	}
	upstream := make(map[string]bool, len(hosts))
	for _, h := range hosts {
		upstream[strings.ToLower(h)] = true
	}
	var moved []AutomationPolicy
	kept := app.Automation.Policies[:0:0]
	for _, p := range app.Automation.Policies {
		var match, rest []string
		for _, s := range p.Subjects {
			if upstream[strings.ToLower(s)] {
				match = append(match, s)
				continue
			}
			rest = append(rest, s)
		}
		if len(match) > 0 {
			moved = addInternalSubjects(moved, p, match)
		}
		if len(rest) > 0 {
			p.Subjects = rest
			kept = append(kept, p)
		}
	}
	if len(moved) == 0 {
		return
	}
	app.Automation.Policies = append(moved, kept...)
}

// addInternalSubjects groups moved subjects by on-demand mode and keeps the fallback lifetime of their old policy.
func addInternalSubjects(moved []AutomationPolicy, from AutomationPolicy, subjects []string) []AutomationPolicy {
	issuer := NewInternalIssuer()
	for _, i := range from.Issuers {
		if in, ok := i.(InternalIssuer); ok {
			issuer = in
		}
	}
	for i := range moved {
		if moved[i].OnDemand == from.OnDemand && moved[i].Issuers[0] == any(issuer) {
			moved[i].Subjects = append(moved[i].Subjects, subjects...)
			return moved
		}
	}
	return append(moved, AutomationPolicy{Subjects: subjects, Issuers: []any{issuer}, OnDemand: from.OnDemand})
}
