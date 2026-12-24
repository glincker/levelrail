package cloudflarehub

import (
	"slices"
	"strings"
)

// AccountUnknownMessage names the token permissions that reveal the account id.
// With no check, or nothing flagged as missing, it names all of them.
func AccountUnknownMessage(chk *Check) string {
	// ref: bdcddcf3ad54
	var missing, all []string
	for _, d := range featureDefs {
		if d.name != FeatureAccount && d.name != FeatureZones {
			continue
		}
		all = append(all, d.scope)
		if chk != nil && slices.ContainsFunc(chk.Features, func(f Feature) bool { return f.Feature == d.name && f.MissingScope != "" }) {
			missing = append(missing, d.scope)
		}
	}
	if len(missing) == 0 {
		missing = all
	}
	return "the token cannot read its Cloudflare account. Add the permission " + strings.Join(missing, " and ") + ", then recheck the token"
}
