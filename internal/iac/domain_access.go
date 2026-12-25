package iac

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

const (
	gateExternal = "external"
	gateBuiltin  = "builtin"
	// gateDefaultPath is the check path the control plane fills in.
	gateDefaultPath = "/"
)

type accessGateFields struct {
	Provider       string           `json:"provider"`
	AuthURL        string           `json:"auth_url,omitempty"`
	CheckPath      string           `json:"check_path,omitempty"`
	CopyHeaders    []string         `json:"copy_headers,omitempty"`
	TimeoutSeconds int              `json:"timeout_seconds,omitempty"`
	Allow          []gateAllowField `json:"allow,omitempty"`
}

type gateAllowField struct {
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	// Label is the readable name the API returns next to a stored id.
	Label string `json:"label,omitempty"`
}

func accessGateSection() edgeSection {
	// ref: cc26d40d3eae
	sec := typedSection(sectionAccessGate, "auth-gate", func(raw map[string]any) any {
		if raw["configured"] != true || raw["enabled"] != true {
			return nil
		}
		return raw
	}, normGate, checkGate)
	sec.needsRoot, sec.align, sec.loosens = true, alignGate, gateLoosens
	sec.body = func(want map[string]any) map[string]any {
		out, _ := renameKeys(want, snakeName).(map[string]any)
		out["enabled"] = true
		return out
	}
	return sec
}

func normGate(g *accessGateFields) {
	if g.CheckPath == gateDefaultPath || g.Provider == gateBuiltin {
		g.CheckPath = ""
	}
	for i, h := range g.CopyHeaders {
		g.CopyHeaders[i] = http.CanonicalHeaderKey(strings.TrimSpace(h))
	}
}

func checkGate(g *accessGateFields, _ string) error {
	if g.Provider == gateBuiltin {
		if g.AuthURL != "" {
			return errors.New("authUrl applies only to the external provider")
		}
		return nil
	}
	u, err := url.Parse(g.AuthURL)
	switch {
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "":
		return errors.New("authUrl must be an absolute http or https URL")
	case u.User != nil || u.RawQuery != "" || u.Fragment != "":
		return errors.New("authUrl must not hold credentials, a query or a fragment")
	case len(g.Allow) > 0:
		return errors.New("allow applies only to the builtin provider")
	}
	return nil
}

func gateAllow(section map[string]any) []map[string]any {
	list, _ := section["allow"].([]any)
	var out []map[string]any
	for _, e := range list {
		if m, ok := e.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func sameGateRule(live, want map[string]any) bool {
	if textOf(live, "kind") != textOf(want, "kind") {
		return false
	}
	s := textOf(want, "subject")
	label := textOf(live, "label")
	return textOf(live, "subject") == s || label != "" && strings.EqualFold(label, s)
}

// alignGate spells each live rule the way the file does, so an id and the name
// it belongs to never show as a change. Both lists are put in the same order.
func alignGate(have, want map[string]any) map[string]any {
	wanted := gateAllow(want)
	var kept, rest []any
	live := gateAllow(have)
	for _, w := range wanted {
		if slices.ContainsFunc(live, func(l map[string]any) bool { return sameGateRule(l, w) }) {
			kept = append(kept, map[string]any{"kind": textOf(w, "kind"), "subject": textOf(w, "subject")})
		}
	}
	for _, l := range live {
		if slices.ContainsFunc(wanted, func(w map[string]any) bool { return sameGateRule(l, w) }) {
			continue
		}
		subject := textOf(l, "label")
		if subject == "" {
			subject = textOf(l, "subject")
		}
		rest = append(rest, map[string]any{"kind": textOf(l, "kind"), "subject": subject})
	}
	out := copyFields(have)
	delete(out, "allow")
	if all := append(kept, rest...); len(all) > 0 {
		out["allow"] = all
	}
	return out
}

// gateLoosens treats a new external check address as a weakening too: visitor
// sign-in headers go there, and an address read from a repository needs a person's approval.
func gateLoosens(have, want map[string]any) string {
	switch {
	case want == nil:
		return "the sign-in requirement is removed"
	case want["provider"] == gateExternal && want["authUrl"] != have["authUrl"]:
		return "visitor sign-in requests go to a new address"
	case have == nil:
		return ""
	case have["provider"] != want["provider"]:
		return "the sign-in provider changes"
	case have["checkPath"] != want["checkPath"]:
		return "the sign-in check path changes"
	}
	live := gateAllow(have)
	for _, w := range gateAllow(want) {
		if !slices.ContainsFunc(live, func(l map[string]any) bool { return sameGateRule(l, w) }) {
			return "more people are allowed in"
		}
	}
	return ""
}

func basicAuthSection() edgeSection {
	return edgeSection{
		name: sectionBasicAuth, path: "auth", needsRoot: true,
		secrets: map[string]string{"password": "password"},
		canon: func(in map[string]any, _ string) (map[string]any, error) {
			name := strings.TrimSpace(textOf(in, "username"))
			if name == "" {
				return in, errors.New("username is required")
			}
			out := copyFields(in)
			out["username"] = name
			return out, nil
		},
		live: func(raw map[string]any) (map[string]any, error) {
			if raw["enabled"] != true {
				return nil, nil
			}
			return map[string]any{"username": textOf(raw, "username")}, nil
		},
		align: alignSecrets("password"),
		body: func(want map[string]any) map[string]any {
			return map[string]any{"username": want["username"]}
		},
		loosens: func(have, want map[string]any) string {
			if have != nil && want == nil {
				return "the password prompt is removed"
			}
			return ""
		},
	}
}

// alignSecrets copies the declared references onto live, since the API only tells that a value is set.
func alignSecrets(fields ...string) func(have, want map[string]any) map[string]any {
	return func(have, want map[string]any) map[string]any {
		out := copyFields(have)
		for _, f := range fields {
			if ref, declared := want[f]; declared {
				out[f] = ref
			}
		}
		return out
	}
}

func secretRefName(section map[string]any, field string) string {
	ref, _ := section[field].(map[string]any)
	return textOf(ref, secretRefKey)
}
