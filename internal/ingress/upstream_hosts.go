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
	var moved []string
	kept := app.Automation.Policies[:0:0]
	for _, p := range app.Automation.Policies {
		var rest []string
		for _, s := range p.Subjects {
			if upstream[strings.ToLower(s)] {
				moved = append(moved, s)
				continue
			}
			rest = append(rest, s)
		}
		if len(rest) > 0 {
			p.Subjects = rest
			kept = append(kept, p)
		}
	}
	if len(moved) == 0 {
		return
	}
	app.Automation.Policies = append([]AutomationPolicy{{Subjects: moved, Issuers: []any{NewInternalIssuer()}}}, kept...)
}
