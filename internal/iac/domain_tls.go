package iac

import "errors"

const (
	tlsAuto   = "auto"
	tlsCustom = "custom"
)

// tlsSection picks between automatic certificates and an uploaded pair. The
// pair is only ever a secret reference, so a file never holds key material.
func tlsSection() edgeSection {
	// ref: ad7904cabaab
	align := alignSecrets("certificate", "key")
	return edgeSection{
		name: sectionTLS, path: "tls-cert", needsRoot: true, unset: map[string]any{"mode": tlsAuto},
		secrets: map[string]string{"certificate": "cert", "key": "key"},
		canon: func(in map[string]any, _ string) (map[string]any, error) {
			pair := secretRefName(in, "certificate") != "" && secretRefName(in, "key") != ""
			switch {
			case in["mode"] == tlsCustom && !pair:
				return in, errors.New("mode custom needs certificate and key, each as a secretRef")
			case in["mode"] != tlsCustom && (in["certificate"] != nil || in["key"] != nil):
				return in, errors.New("certificate and key apply only to mode custom")
			}
			return in, nil
		},
		live: func(raw map[string]any) (map[string]any, error) {
			if raw["enabled"] == true {
				return map[string]any{"mode": tlsCustom}, nil
			}
			return map[string]any{"mode": tlsAuto}, nil
		},
		align: func(have, want map[string]any) map[string]any {
			if have["mode"] != want["mode"] {
				return have
			}
			return align(have, want)
		},
		body: func(map[string]any) map[string]any { return map[string]any{} },
	}
}
