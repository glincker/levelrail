package iac

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// Sections kept in their file spelling, listed with protections first so a
// new rule is never live before the protection declared next to it.
const (
	sectionAccessGate = "accessGate"
	sectionBasicAuth  = "basicAuth"
	sectionFirewall   = "firewall"
	sectionShield     = "shield"
	sectionGeo        = "geo"
	sectionTLS        = "tls"
	sectionLimits     = "limits"
	sectionTuning     = "tuning"
	sectionCache      = "cache"
	sectionRoutes     = "routes"
	sectionErrorPages = "errorPages"
	sectionNoindex    = "noindex"
)

// edgeSection maps one Domain section between its file form, the API answer and the API write.
type edgeSection struct {
	name, path string
	// unset is what a host without the setting does, for sections that always have a value.
	unset map[string]any
	// needsRoot marks sections whose write route is root only.
	needsRoot bool
	// secrets maps a secretRef field of the section to its write-only API field.
	secrets map[string]string
	// canon validates the declared section and returns its canonical file form.
	canon func(in map[string]any, host string) (map[string]any, error)
	// live turns the API answer into the canonical file form; nil means not configured.
	live func(raw map[string]any) (map[string]any, error)
	// body builds the write from the canonical form; nil sends it with API field names.
	body func(want map[string]any) map[string]any
	// align rewrites live into the spelling of want, which is nil for a clear or an export.
	align func(have, want map[string]any) map[string]any
	// loosens says how want protects less than have, or "". Either side may be nil.
	loosens loosensFunc
}

type loosensFunc func(have, want map[string]any) string

type limitsFields struct {
	MaxBodyBytes        int64 `json:"max_body_bytes,omitempty"`
	ReadTimeoutSeconds  int   `json:"read_timeout_seconds,omitempty"`
	WriteTimeoutSeconds int   `json:"write_timeout_seconds,omitempty"`
}

type tuningFields struct {
	Preset                       string `json:"preset,omitempty"`
	Compression                  bool   `json:"compression,omitempty"`
	Streaming                    bool   `json:"streaming,omitempty"`
	WebSocket                    bool   `json:"websocket,omitempty"`
	DialTimeoutSeconds           int    `json:"dial_timeout_seconds,omitempty"`
	ResponseHeaderTimeoutSeconds int    `json:"response_header_timeout_seconds,omitempty"`
	StreamTimeoutSeconds         int    `json:"stream_timeout_seconds,omitempty"`
	StreamCloseDelaySeconds      int    `json:"stream_close_delay_seconds,omitempty"`
}

type errorPagesFields struct {
	Pages []errorPageFields `json:"pages"`
}

type errorPageFields struct {
	StatusCode int    `json:"status_code"`
	Body       string `json:"body"`
}

var edgeSections = []edgeSection{
	accessGateSection(),
	basicAuthSection(),
	firewallSection(),
	withLoosens(typedSection(sectionShield, "shield", configuredSpec, normShield, func(s *trafficpolicy.Shield, _ string) error {
		return s.Validate(domainLimits())
	}), shieldLoosens),
	withLoosens(typedSection(sectionGeo, "geo", configuredSpec, normGeo, func(g *trafficpolicy.Geo, _ string) error {
		return g.Validate(domainLimits())
	}), geoLoosens),
	tlsSection(),
	withLoosens(typedSection(sectionLimits, "limits", configuredFlat, nil, func(l *limitsFields, _ string) error {
		switch {
		case *l == (limitsFields{}):
			return errors.New("set at least one limit, or clear: true to remove them")
		case l.MaxBodyBytes != 0 && l.MaxBodyBytes < store.MinDomainBodyBytes:
			return fmt.Errorf("maxBodyBytes must be 0 (no limit) or at least %d", store.MinDomainBodyBytes)
		}
		return nil
	}), limitsLoosens),
	typedSection(sectionTuning, "tuning", configuredFlat, nil, checkTuning),
	typedSection(sectionCache, "cache", configuredRules, nil, func(c *trafficpolicy.Cache, _ string) error {
		if len(c.Rules) == 0 {
			return errNoRules
		}
		return c.Validate(domainLimits())
	}),
	typedSection(sectionRoutes, "forwarders", configuredRules, normRoutes, func(f *trafficpolicy.Forwarders, host string) error {
		if len(f.Rules) == 0 {
			return errNoRules
		}
		return f.Validate(domainLimits(), trafficpolicy.Context{Domain: host})
	}),
	typedSection(sectionErrorPages, "error-pages", func(raw map[string]any) any {
		if pages, _ := raw["pages"].([]any); len(pages) > 0 {
			return raw
		}
		return nil
	}, normErrorPages, checkErrorPages),
	{
		name: sectionNoindex, path: "search-visibility", unset: map[string]any{"hidden": false},
		canon: func(in map[string]any, _ string) (map[string]any, error) { return in, nil },
		live: func(raw map[string]any) (map[string]any, error) {
			return map[string]any{"hidden": raw["hidden"] == true}, nil
		},
	},
}

var errNoRules = errors.New("needs at least one rule; use clear: true to remove the section")

func domainLimits() trafficpolicy.Limits { return trafficpolicy.LimitsFromEnv(os.Getenv) }

func withLoosens(s edgeSection, fn loosensFunc) edgeSection {
	// ref: fcb6c41b30f5
	s.loosens = fn
	return s
}

func configuredSpec(raw map[string]any) any {
	if raw["configured"] != true {
		return nil
	}
	return raw["spec"]
}

func configuredFlat(raw map[string]any) any {
	if raw["configured"] != true {
		return nil
	}
	return raw
}

// configuredRules treats a saved section without rules as unset, since it does nothing.
func configuredRules(raw map[string]any) any {
	spec, _ := configuredSpec(raw).(map[string]any)
	if rules, _ := spec["rules"].([]any); len(rules) == 0 {
		return nil
	}
	return spec
}

// typedSection runs both the file and the live side through the API type T,
// so equal settings always have equal canonical forms.
func typedSection[T any](name, path string, pick func(raw map[string]any) any, norm func(*T), check func(*T, string) error) edgeSection {
	decode := func(in any, strict bool) (*T, error) {
		raw, err := json.Marshal(renameKeys(in, snakeName))
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		if strict {
			dec.DisallowUnknownFields()
		}
		v := new(T)
		if err := dec.Decode(v); err != nil {
			return nil, err
		}
		if norm != nil {
			norm(v)
		}
		return v, nil
	}
	return edgeSection{
		name: name, path: path,
		canon: func(in map[string]any, host string) (map[string]any, error) {
			v, err := decode(in, true)
			if err != nil {
				return nil, err
			}
			return fileForm(v), check(v, host)
		},
		live: func(raw map[string]any) (map[string]any, error) {
			spec := pick(raw)
			if spec == nil {
				return nil, nil
			}
			v, err := decode(spec, false)
			if err != nil {
				return nil, err
			}
			return fileForm(v), nil
		},
	}
}

func fileForm(v any) map[string]any {
	out, _ := renameKeys(toMap(v), camelName).(map[string]any)
	return out
}

// renameKeys renames every map key below v and drops null and empty lists.
func renameKeys(v any, rename func(string) string) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, child := range t {
			if list, isList := child.([]any); child == nil || isList && len(list) == 0 {
				continue
			}
			out[rename(k)] = renameKeys(child, rename)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = renameKeys(e, rename)
		}
		return out
	}
	return v
}

func snakeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsUpper(r) {
			b.WriteByte('_')
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

var snakeWordRe = regexp.MustCompile(`_([a-z0-9])`)

func camelName(s string) string {
	return snakeWordRe.ReplaceAllStringFunc(s, func(m string) string { return strings.ToUpper(m[1:]) })
}

func normShield(s *trafficpolicy.Shield) { s.UnderAttackUntil = nil }

func normGeo(g *trafficpolicy.Geo) {
	for i, c := range g.Countries {
		g.Countries[i] = strings.ToUpper(c)
	}
	g.Countries = sortedUnique(g.Countries)
	if g.Unknown == trafficpolicy.GeoUnknownAllow {
		g.Unknown = ""
	}
}

// normRoutes drops values that only spell out a default.
func normRoutes(f *trafficpolicy.Forwarders) {
	for i := range f.Rules {
		r := &f.Rules[i]
		if r.WebSocketEnabled() {
			r.WebSocket = nil
		}
		bare := *r
		bare.Host = ""
		if r.Host == bare.HostMode() {
			r.Host = ""
		}
	}
}

func normErrorPages(p *errorPagesFields) {
	slices.SortFunc(p.Pages, func(a, b errorPageFields) int { return cmp.Compare(a.StatusCode, b.StatusCode) })
}

func checkErrorPages(p *errorPagesFields, _ string) error {
	if len(p.Pages) == 0 {
		return errors.New("needs at least one page; use clear: true to remove them")
	}
	for i, page := range p.Pages {
		if page.Body == "" {
			return fmt.Errorf("page %d needs a body", page.StatusCode)
		}
		if i > 0 && p.Pages[i-1].StatusCode == page.StatusCode {
			return fmt.Errorf("status %d is declared twice", page.StatusCode)
		}
	}
	return nil
}

func checkTuning(t *tuningFields, _ string) error {
	rest := *t
	rest.Preset = ""
	switch {
	case rest == (tuningFields{}):
		return errors.New("turn on at least one setting, or use clear: true to remove them")
	case t.Compression && (t.Streaming || t.WebSocket):
		return errors.New("compression cannot be combined with streaming or websocket")
	case !t.WebSocket && (t.StreamTimeoutSeconds != 0 || t.StreamCloseDelaySeconds != 0):
		return errors.New("streamTimeoutSeconds and streamCloseDelaySeconds need websocket on")
	}
	return nil
}

func firewallSection() edgeSection {
	return edgeSection{
		name: sectionFirewall, path: "waf", loosens: firewallLoosens,
		canon: func(in map[string]any, _ string) (map[string]any, error) {
			out := firewallForm(textOf(in, "mode"), numberOf(in, "rateLimitRps"), numberOf(in, "rateLimitBurst"))
			switch {
			case out["mode"] == firewallOff && numberOf(out, "rateLimitRps") == 0:
				return out, errors.New("set mode or rateLimitRps, or use clear: true to turn both off")
			case numberOf(out, "rateLimitBurst") > 0 && numberOf(out, "rateLimitRps") == 0:
				return out, errors.New("rateLimitBurst needs rateLimitRps")
			}
			return out, nil
		},
		live: func(raw map[string]any) (map[string]any, error) {
			mode := firewallOff
			if raw["waf_enabled"] == true {
				mode = textOf(raw, "waf_mode")
			}
			rps := numberOf(raw, "rate_limit_rps")
			if mode == firewallOff && rps == 0 {
				return nil, nil
			}
			return firewallForm(mode, rps, numberOf(raw, "rate_limit_burst")), nil
		},
		body: func(want map[string]any) map[string]any {
			out := map[string]any{"waf_enabled": want["mode"] != firewallOff, "rate_limit_rps": numberOf(want, "rateLimitRps"), "rate_limit_burst": numberOf(want, "rateLimitBurst")}
			if want["mode"] != firewallOff {
				out["waf_mode"] = want["mode"]
			}
			return out
		},
	}
}

const firewallOff = "off"

func firewallForm(mode string, rps, burst float64) map[string]any {
	if mode == "" {
		mode = firewallOff
	}
	out := map[string]any{"mode": mode}
	if rps != 0 {
		out["rateLimitRps"] = rps
	}
	if burst != 0 && rps != 0 {
		out["rateLimitBurst"] = burst
	}
	return out
}

func textOf(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

// numberOf reads a number from decoded YAML (int) or JSON (float64).
func numberOf(m map[string]any, k string) float64 {
	switch n := m[k].(type) {
	case float64:
		return n
	case int:
		return float64(n)
	}
	return 0
}

// raised reports a cap that was lifted: removed, or set higher than before. Zero means no cap.
func raised(have, want map[string]any, k string) bool {
	h, w := numberOf(have, k), numberOf(want, k)
	return h > 0 && (w == 0 || w > h)
}

// gained reports entries of want's list that have lacks.
func gained(have, want map[string]any, k string) bool {
	old := stringList(have[k])
	return slices.ContainsFunc(stringList(want[k]), func(s string) bool { return !slices.Contains(old, s) })
}

func firewallLoosens(have, want map[string]any) string {
	if have == nil {
		return ""
	}
	rank := []string{firewallOff, "detect", "block"}
	switch {
	case want == nil:
		return "the firewall and rate limit are removed"
	case slices.Index(rank, textOf(want, "mode")) < slices.Index(rank, textOf(have, "mode")):
		return "the firewall mode drops from " + textOf(have, "mode") + " to " + textOf(want, "mode")
	case raised(have, want, "rateLimitRps"), numberOf(have, "rateLimitRps") > 0 && numberOf(want, "rateLimitBurst") > numberOf(have, "rateLimitBurst"):
		return "the rate limit is raised or removed"
	}
	return ""
}

func shieldLoosens(have, want map[string]any) string {
	if have == nil || have["enabled"] != true {
		return ""
	}
	burst := func(m map[string]any) float64 {
		if b := numberOf(m, "burst"); b > 0 {
			return b
		}
		return max(1, float64(int(numberOf(m, "ratePerMinute"))/6))
	}
	switch {
	case want == nil || want["enabled"] != true:
		return "abuse protection is turned off"
	case raised(have, want, "ratePerMinute"), raised(have, want, "maxConcurrent"), raised(have, want, "maxBodyBytes"),
		numberOf(have, "ratePerMinute") > 0 && burst(want) > burst(have):
		return "an abuse limit is raised or removed"
	case have["blockBots"] == true && want["blockBots"] != true, gained(want, have, "botAgents"):
		return "fewer bots are blocked"
	case gained(have, want, "allow"):
		return "more addresses skip abuse protection"
	}
	return ""
}

func geoLoosens(have, want map[string]any) string {
	if have == nil {
		return ""
	}
	mode := textOf(have, "mode")
	switch {
	case want == nil:
		return "country rules are removed"
	case mode != textOf(want, "mode"):
		return "the country rule changes from " + mode + " to " + textOf(want, "mode")
	case mode == trafficpolicy.GeoAllow && gained(have, want, "countries"), mode == trafficpolicy.GeoDeny && gained(want, have, "countries"):
		return "more countries are let in"
	case have["unknown"] == trafficpolicy.GeoUnknownBlock && want["unknown"] != trafficpolicy.GeoUnknownBlock:
		return "visitors from unknown countries are let in"
	case gained(have, want, "exempt"):
		return "more addresses skip the country rule"
	}
	return ""
}

func cleared(section map[string]any) bool { return section["clear"] == true }

// buildEdge validates the declared edge sections and stores their canonical forms.
func buildEdge(d *Document, r *Resource, declared map[string]any, s *issueSink, opts Options) {
	for i := range edgeSections {
		sec := &edgeSections[i]
		raw, managed := declared[sec.name]
		if !managed {
			continue
		}
		path := "spec." + sec.name
		in, ok := raw.(map[string]any)
		if hidden, isBool := raw.(bool); isBool && sec.name == sectionNoindex {
			in, ok = map[string]any{"hidden": hidden}, true
		}
		if !ok {
			s.at(path, "must be an object")
			continue
		}
		if cleared(in) {
			if len(in) > 1 {
				s.at(path, "clear removes the section and cannot be combined with other fields")
			}
			r.Fields[sec.name] = map[string]any{"clear": true}
			continue
		}
		in = copyFields(in)
		delete(in, "clear")
		resolved, _ := resolveEdge(in, "", path, s, opts).(map[string]any)
		out, err := sec.canon(resolved, d.Name)
		reportEdge(s, path, err)
		r.Fields[sec.name] = out
		for field := range sec.secrets {
			if name := secretRefName(out, field); name != "" {
				r.SecretRefs = append(r.SecretRefs, name)
			}
		}
	}
	r.SecretRefs = sortedUnique(r.SecretRefs)
}

// reportEdge points each field problem at its own line, in file spelling.
func reportEdge(s *issueSink, path string, err error) {
	if err == nil {
		return
	}
	ve, ok := trafficpolicy.AsValidationError(err)
	if !ok {
		s.at(path, "%v", err)
		return
	}
	for _, f := range ve.Fields {
		at := path
		if f.Field != "" {
			at += "." + strings.NewReplacer("[", ".", "]", "").Replace(camelName(f.Field))
		}
		s.at(at, "%s", f.Message)
	}
}

// resolveEdge substitutes variables in every string and refuses values that look like credentials.
func resolveEdge(v any, key, path string, s *issueSink, opts Options) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, child := range t {
			out[k] = resolveEdge(child, edgeKey(t, k), path+"."+k, s, opts)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = resolveEdge(e, key, fmt.Sprintf("%s.%d", path, i), s, opts)
		}
		return out
	case string:
		if key == secretRefKey {
			return t
		}
		out, ok := resolveLiteral(key, t, path, s, opts)
		if ok && edgeSecret(key, out) {
			s.at(path, "looks like a credential; credentials cannot be set from files")
		}
		return out
	}
	return v
}

// secretRefKey names the one string that is a reference, never a value.
const secretRefKey = "secretRef"

// edgeKey picks the name the credential check judges a value by: the header a
// match value belongs to, or a neutral one for paths and ids that only look random.
func edgeKey(parent map[string]any, field string) string {
	switch field {
	case "value":
		return textOf(parent, "name")
	case "path", "checkPath", "rewritePrefix", "subject":
		return "VERSION"
	case secretRefKey:
		return secretRefKey
	}
	return ""
}

// edgeSecret also catches credentials a URL or a named header would carry.
func edgeSecret(key, value string) bool {
	return key != "" && headerLooksSecret(key, value) || looksSecret(key, value) || hideTarget(value) != any(value)
}

func holdsCredential(v any, key string) bool {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			if holdsCredential(child, edgeKey(t, k)) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(t, func(e any) bool { return holdsCredential(e, key) })
	case string:
		return t != "" && key != secretRefKey && edgeSecret(key, t)
	}
	return false
}

// routeApps lists the apps a Domain's path rules send traffic to.
func routeApps(fields map[string]any) []string {
	section, _ := fields[sectionRoutes].(map[string]any)
	rules, _ := section["rules"].([]any)
	var out []string
	for _, raw := range rules {
		if rule, _ := raw.(map[string]any); rule["action"] == trafficpolicy.ActionApp {
			out = append(out, textOf(rule, "app"))
		}
	}
	return sortedUnique(out)
}
