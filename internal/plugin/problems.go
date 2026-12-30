package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"
)

// ManifestProblem is one thing wrong with a manifest, with the field and what to do.
type ManifestProblem struct {
	Field   string `json:"field"`
	Message string `json:"message"`
	Fix     string `json:"fix"`
}

// ManifestReport is every problem found. Valid is exactly what ParseManifest says.
type ManifestReport struct {
	Valid    bool              `json:"valid"`
	Problems []ManifestProblem `json:"problems"`
	Warnings []ManifestProblem `json:"warnings"`
}

var fieldFixes = map[string]string{
	"api_version":                "set api_version: 1",
	"name":                       "use 2 to 40 lowercase letters, digits or dashes, starting with a letter",
	"version":                    "set a version such as 0.1.0",
	"kind":                       "use notification_channel, dns_provider, panel_provider or cloud_provider",
	"publisher":                  "set publisher to your name, 80 characters at most",
	"display_name":               "use at most 40 printable characters",
	"description":                "keep the description within 400 characters",
	"image":                      "push the image and pin it as name@sha256:<64 hex>, tags are refused",
	"abilities":                  "use read and, if needed, read:sensitive",
	"outbound_hosts":             "list bare hostnames without scheme, port, path or wildcard",
	"outbound_hosts_from_config": "list config field names such as base_url",
	"contract_version":           "set contract_version to one this release speaks",
	"contributes":                "check the panel, widget and command fields against docs/plugins.md",
}

const defaultFix = "see the manifest fields in docs/plugins.md"

func manifestProblem(field, msg string) ManifestProblem {
	// ref: 5e7a049520ed
	fix, ok := fieldFixes[field]
	if !ok {
		fix = defaultFix
	}
	return ManifestProblem{Field: field, Message: strings.TrimPrefix(msg, "plugin: "), Fix: fix}
}

// CheckManifest runs the server's rules and gathers as many problems as it can at once.
func CheckManifest(raw []byte) ManifestReport {
	rep := ManifestReport{Problems: []ManifestProblem{}, Warnings: []ManifestProblem{}}
	_, parseErr := ParseManifest(raw)
	rep.Valid = parseErr == nil
	var m Manifest
	if len(raw) <= maxManifestBytes && yaml.Unmarshal(raw, &m) == nil {
		rep.Warnings = manifestWarnings(m)
		if !rep.Valid {
			rep.Problems = manifestProblems(raw, m)
		}
	}
	if parseErr == nil {
		return rep
	}
	// The parser's own answer is always listed unless a field above already covers it.
	msg := strings.TrimPrefix(parseErr.Error(), "plugin: ")
	field := errorField(msg)
	if !slices.ContainsFunc(rep.Problems, func(p ManifestProblem) bool {
		return p.Message == msg || (field != "" && p.Field == field)
	}) {
		rep.Problems = append(rep.Problems, manifestProblem(field, msg))
	}
	return rep
}

func errorField(msg string) string {
	for _, k := range []struct{ word, field string }{
		{"outbound_hosts_from_config", "outbound_hosts_from_config"}, {"outbound host", "outbound_hosts"}, {"outbound_hosts", "outbound_hosts"},
		{"api_version", "api_version"}, {"contract_version", "contract_version"}, {"display_name", "display_name"},
		{"ability", "abilities"}, {"abilities", "abilities"}, {"image", "image"}, {"panel", "contributes"}, {"command", "contributes"},
		{"kind", "kind"}, {"publisher", "publisher"}, {"version", "version"}, {"name", "name"},
	} {
		if strings.Contains(msg, k.word) {
			return k.field
		}
	}
	return ""
}

func manifestProblems(raw []byte, m Manifest) []ManifestProblem {
	out := []ManifestProblem{}
	add := func(field string, err error) {
		if err != nil {
			out = append(out, manifestProblem(field, err.Error()))
		}
	}
	add("display_name", validateDisplayName(m.DisplayName))
	abilitiesOK := true
	for _, a := range m.Abilities {
		if _, err := normalizeAbilities([]string{a}); err != nil {
			abilitiesOK = false
			add("abilities", err)
		}
	}
	for _, h := range m.OutboundHosts {
		if !hostPattern().MatchString(strings.ToLower(strings.TrimSpace(h))) {
			add("outbound_hosts", invalid("outbound host %q is not a bare hostname", h))
		} else if m.Kind == KindCloudProvider {
			add("outbound_hosts", CheckCloudHost(h))
		}
	}
	for _, f := range m.OutboundHostsFromConfig {
		if !configFieldPattern().MatchString(strings.TrimSpace(f)) {
			add("outbound_hosts_from_config", invalid("outbound_hosts_from_config name %q is not a valid config field name", f))
		}
	}
	add("contributes", m.Readiness.validateCapabilities())
	if abilitiesOK {
		panels := m
		panels.Abilities, _ = normalizeAbilities(m.Abilities)
		add("contributes", panels.validatePanels())
	}
	return append(out, schemaProblems(raw, out)...)
}

// schemaProblems lists every schema violation for fields the rules above did not name.
func schemaProblems(raw []byte, known []ManifestProblem) []ManifestProblem {
	sch, err := compiledManifestSchema()
	if err != nil {
		return nil
	}
	var generic any
	if yaml.Unmarshal(raw, &generic) != nil {
		return nil
	}
	asJSON, err := json.Marshal(generic)
	if err != nil {
		return nil
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(asJSON))
	if err != nil {
		return nil
	}
	var ve *jsonschema.ValidationError
	if !errors.As(sch.Validate(inst), &ve) {
		return nil
	}
	var out []ManifestProblem
	var walk func(u jsonschema.OutputUnit)
	walk = func(u jsonschema.OutputUnit) {
		for _, c := range u.Errors {
			walk(c)
		}
		if u.Error == nil || len(u.Errors) > 0 {
			return
		}
		field, rest, _ := strings.Cut(strings.TrimPrefix(u.InstanceLocation, "/"), "/")
		if slices.ContainsFunc(known, func(p ManifestProblem) bool { return p.Field == field && field != "" }) {
			return
		}
		msg := u.Error.String()
		if rest != "" {
			msg = rest + ": " + msg
		}
		out = append(out, manifestProblem(field, msg))
	}
	walk(*ve.BasicOutput())
	return out
}

// manifestWarnings flags what the server accepts but a publisher should not ship.
func manifestWarnings(m Manifest) []ManifestProblem {
	out := []ManifestProblem{}
	if m.Digest() == PlaceholderDigest {
		out = append(out, ManifestProblem{Field: "image", Message: "the image digest is a placeholder, so there is no image to pull and the manifest cannot be signed", Fix: "push the image and put its real digest after @"})
	}
	for _, h := range m.OutboundHosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if isSharedSuffix(h) || !strings.Contains(h, ".") || net.ParseIP(h) != nil {
			out = append(out, ManifestProblem{Field: "outbound_hosts", Message: "outbound host " + h + " is not one specific public hostname", Fix: "name the exact API host the plugin calls"})
		}
	}
	return out
}
