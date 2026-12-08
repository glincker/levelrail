package api

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const tlsMinVersionFloor = "1.2"

// tlsMinVersionFix raises a legacy or imported TLS floor below 1.2 to 1.2 through the runtime setting.
func (rt *Router) tlsMinVersionFix() fixit.Fix {
	// ref: 3bd22b46f4d2
	return fixit.Fix{
		ID: "settings.ingress.tls_min_version", CheckID: "tls_min_version_low", Subject: "security", Kind: fixit.KindAuto,
		Title: "Raise the minimum TLS version to 1.2",
		Why:   "Versions below TLS 1.2 have known weaknesses and almost no clients still need them.",
		Risk:  fixit.RiskSafe, Reversible: true, Needs: AbilityRoot,
		Detect: func(ctx context.Context) (fixit.Applicability, error) {
			a := fixit.Applicability{Changes: []fixit.Change{}}
			cur := rt.tlsMinVersionNow(ctx)
			if cur == "" || cur == "1.2" || cur == "1.3" {
				return a, nil
			}
			a.Failing = true
			a.Detail = fmt.Sprintf("the minimum TLS version is %s", cur)
			a.Signature = "tls_min_version:" + cur
			a.Changes = []fixit.Change{{Label: "Set ingress.tls_min_version to " + tlsMinVersionFloor, Detail: "applies live, no restart"}}
			return a, nil
		},
		Run: func(ctx context.Context, in fixit.Input) error {
			if rt.runtimeSettings == nil {
				return fixit.ErrCannotFixHere
			}
			raw, err := json.Marshal(tlsMinVersionFloor)
			if err != nil {
				return fmt.Errorf("fixit: encode tls floor: %w", err)
			}
			if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyIngressTLSMinVersion, raw, in.Actor); err != nil {
				return fmt.Errorf("fixit: save tls min version: %w", err)
			}
			return nil
		},
	}
}

func (rt *Router) tlsMinVersionNow(ctx context.Context) string {
	if rt.runtimeSettings == nil {
		return ""
	}
	return rt.runtimeSettings.String(ctx, runtimesettings.KeyIngressTLSMinVersion)
}
