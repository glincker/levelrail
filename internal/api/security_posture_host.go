package api

import "github.com/glincker/levelrail/internal/hostdiag"

const hostHardeningLink = "/security?tab=server"

var hostPostureRules = map[string]struct{ id, severity string }{
	hostdiag.CheckSSHPassword:     {"host_ssh_password_login", postureHigh},
	hostdiag.CheckSSHRoot:         {"host_ssh_root_login", postureHigh},
	hostdiag.CheckSecurityUpdates: {"host_security_updates_off", postureMedium},
}

// WithHostHardening supplies the read only host configuration check. Without it
// the posture carries no host items, so tests never read the machine they run on.
func WithHostHardening(check func() hostdiag.HardeningReport) Option {
	// ref: bc9141ee0fdc
	return func(rt *Router) { rt.sec.hardening = check }
}

// hostHardeningRules maps the host checks to posture items. An unproven one is
// unknown and marked unverifiable, since a container install can never prove it.
func hostHardeningRules(in postureInput) []postureItem {
	if in.Hardening == nil {
		return nil
	}
	var items []postureItem
	for _, c := range in.Hardening.Checks {
		rule, ok := hostPostureRules[c.ID]
		if !ok {
			continue
		}
		switch c.Status {
		case hostdiag.HardeningPass:
			items = append(items, pass(rule.id, rule.severity))
		case hostdiag.HardeningFail:
			items = append(items, failing(rule.id, rule.severity, nil,
				&postureFix{Kind: postureFixLink, Link: hostHardeningLink, CLI: "security host plan"}))
		default:
			it := unknown(rule.id, rule.severity, c.Reason)
			it.Unverifiable = true
			items = append(items, it)
		}
	}
	return items
}
