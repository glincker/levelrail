package drift

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"slices"

	"github.com/glincker/levelrail/internal/proxyroutes"
)

// Judge says whether a finding may be offered a fix; the caller supplies it.
type Judge interface {
	OfferFix(class, reason string) bool
}

// Pending is one saved change the running container does not have yet.
type Pending struct {
	Kind  string
	Keys  []string
	Since string
}

var explanations = map[string]string{
	"env_pending":    "Saved variables differ from the running container.",
	"secret_pending": "A secret changed after the running container started.",
	"config_pending": "Saved settings differ from the running container.",
	"route_missing":  "The proxy has no route file for this domain.",
	"route_stale":    "The proxy route file differs from the saved settings.",
	"route_error":    "The proxy route for this domain cannot be written or read.",
	"check_failed":   "This could not be checked, so it is not known to be in sync.",
}

// Runtime reports the pending changes of one app.
func Runtime(app string, pending []Pending) []Finding {
	// ref: 3ab8ade36538
	var out []Finding
	for _, p := range pending {
		f := Finding{
			Class: ClassRuntime, Kind: ResourceApp, Resource: app, App: app,
			Reason: p.Kind + "_pending", Keys: p.Keys, Since: p.Since,
		}
		f.Fix = &Fix{Method: "POST", Path: "/api/v1/apps/" + url.PathEscape(app) + "/apply-pending"}
		out = append(out, f)
	}
	return out
}

// Route reports one planned proxy route; a written route is not a finding.
func Route(domain, app, state, detail string) (Finding, bool) {
	if state == proxyroutes.StateWritten {
		return Finding{}, false
	}
	return Finding{
		Class: ClassRoute, Kind: ResourceDomain, Resource: domain, App: app,
		Reason: "route_" + state, Detail: detail,
		Fix: &Fix{Method: "POST", Path: "/api/v1/system/proxy-integration/apply"},
	}, true
}

// Unknown reports a check that failed, so it is never read as in sync.
func Unknown(kind, resource, app string) Finding {
	return Finding{Class: ClassUnknown, Kind: kind, Resource: resource, App: app, Reason: "check_failed"}
}

// Finalize sets ids and explanations, drops fixes the judge refuses and sorts.
func Finalize(findings []Finding, judge Judge) []Finding {
	out := make([]Finding, 0, len(findings))
	for _, f := range findings {
		sum := sha256.Sum256([]byte(f.Class + "\x00" + f.Kind + "\x00" + f.Resource + "\x00" + f.Reason))
		f.ID = hex.EncodeToString(sum[:6])
		f.Explanation = explanations[f.Reason]
		if f.Fix != nil && !judge.OfferFix(f.Class, f.Reason) {
			f.Fix = nil
		}
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.Resource, b.Resource), cmp.Compare(a.Reason, b.Reason))
	})
	return out
}
