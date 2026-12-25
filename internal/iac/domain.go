package iac

import (
	"net/url"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// Domain sections with their own file types, in the order they are planned and written.
const (
	sectionRedirect  = "redirect"
	sectionRedirects = "redirects"
	sectionHeaders   = "headers"
)

var domainSections = []string{sectionRedirect, sectionRedirects, sectionHeaders}

type domainRedirect struct {
	Clear  bool   `yaml:"clear,omitempty" json:"clear,omitempty"`
	To     string `yaml:"to,omitempty" json:"to,omitempty"`
	Status int    `yaml:"status,omitempty" json:"status,omitempty"`
}

type domainRedirects struct {
	Clear            bool   `yaml:"clear,omitempty" json:"clear,omitempty"`
	ForceHTTPS       bool   `yaml:"forceHttps,omitempty" json:"forceHttps,omitempty"`
	ForceHTTPSStatus int    `yaml:"forceHttpsStatus,omitempty" json:"forceHttpsStatus,omitempty"`
	TrailingSlash    string `yaml:"trailingSlash,omitempty" json:"trailingSlash,omitempty"`
	LowercaseHost    bool   `yaml:"lowercaseHost,omitempty" json:"lowercaseHost,omitempty"`
}

type domainHeaderRule struct {
	Set    string `yaml:"set,omitempty" json:"set,omitempty"`
	Add    string `yaml:"add,omitempty" json:"add,omitempty"`
	Remove string `yaml:"remove,omitempty" json:"remove,omitempty"`
	Value  string `yaml:"value,omitempty" json:"value,omitempty"`
}

type domainSecurity struct {
	HSTS                  bool   `yaml:"hsts,omitempty" json:"hsts,omitempty"`
	HSTSMaxAge            int    `yaml:"hstsMaxAge,omitempty" json:"hstsMaxAge,omitempty"`
	HSTSIncludeSubdomains bool   `yaml:"hstsIncludeSubdomains,omitempty" json:"hstsIncludeSubdomains,omitempty"`
	ContentTypeOptions    bool   `yaml:"contentTypeOptions,omitempty" json:"contentTypeOptions,omitempty"`
	FrameOptions          string `yaml:"frameOptions,omitempty" json:"frameOptions,omitempty"`
	ReferrerPolicy        string `yaml:"referrerPolicy,omitempty" json:"referrerPolicy,omitempty"`
	PermissionsPolicy     string `yaml:"permissionsPolicy,omitempty" json:"permissionsPolicy,omitempty"`
}

type domainCORS struct {
	Origins       []string `yaml:"origins" json:"origins"`
	Methods       []string `yaml:"methods,omitempty" json:"methods,omitempty"`
	Headers       []string `yaml:"headers,omitempty" json:"headers,omitempty"`
	ExposeHeaders []string `yaml:"exposeHeaders,omitempty" json:"exposeHeaders,omitempty"`
	Credentials   bool     `yaml:"credentials,omitempty" json:"credentials,omitempty"`
	MaxAgeSeconds int      `yaml:"maxAgeSeconds,omitempty" json:"maxAgeSeconds,omitempty"`
	Preflight     bool     `yaml:"preflight,omitempty" json:"preflight,omitempty"`
}

type domainHeaders struct {
	Clear           bool               `yaml:"clear,omitempty" json:"clear,omitempty"`
	Request         []domainHeaderRule `yaml:"request,omitempty" json:"request,omitempty"`
	Response        []domainHeaderRule `yaml:"response,omitempty" json:"response,omitempty"`
	Security        *domainSecurity    `yaml:"security,omitempty" json:"security,omitempty"`
	CORS            *domainCORS        `yaml:"cors,omitempty" json:"cors,omitempty"`
	HideServer      bool               `yaml:"hideServer,omitempty" json:"hideServer,omitempty"`
	ForwardedPrefix string             `yaml:"forwardedPrefix,omitempty" json:"forwardedPrefix,omitempty"`
}

func (r domainRedirect) normalized() domainRedirect {
	if !r.Clear && r.Status == 0 {
		r.Status = store.DomainRedirectPermanent
	}
	return r
}

func (r domainRedirects) normalized() domainRedirects {
	if r.ForceHTTPSStatus == 308 {
		r.ForceHTTPSStatus = 0
	}
	if r.TrailingSlash == trafficpolicy.SlashOff {
		r.TrailingSlash = ""
	}
	return r
}

func (r domainRedirects) policy() trafficpolicy.Redirects {
	return trafficpolicy.Redirects{ForceHTTPS: r.ForceHTTPS, ForceHTTPSStatus: r.ForceHTTPSStatus, TrailingSlash: r.TrailingSlash, LowercaseHost: r.LowercaseHost}
}

func redirectsFromPolicy(p trafficpolicy.Redirects) domainRedirects {
	return domainRedirects{ForceHTTPS: p.ForceHTTPS, ForceHTTPSStatus: p.ForceHTTPSStatus, TrailingSlash: p.TrailingSlash, LowercaseHost: p.LowercaseHost}.normalized()
}

func (h domainHeaders) policy() trafficpolicy.Headers {
	out := trafficpolicy.Headers{Rules: []trafficpolicy.HeaderRule{}, HideServer: h.HideServer, ForwardedPrefix: h.ForwardedPrefix}
	add := func(side string, rules []domainHeaderRule) {
		for _, r := range rules {
			op, name := r.opName()
			out.Rules = append(out.Rules, trafficpolicy.HeaderRule{Side: side, Op: op, Name: name, Value: r.Value})
		}
	}
	add(trafficpolicy.SideRequest, h.Request)
	add(trafficpolicy.SideResponse, h.Response)
	if s := h.Security; s != nil {
		p := trafficpolicy.SecurityPreset(*s)
		out.Security = &p
	}
	if c := h.CORS; c != nil {
		p := trafficpolicy.CORSPreset(*c)
		out.CORS = &p
	}
	return out
}

// headersFromPolicy groups rules by side; order only matters within a side.
func headersFromPolicy(p trafficpolicy.Headers) domainHeaders {
	h := domainHeaders{HideServer: p.HideServer, ForwardedPrefix: p.ForwardedPrefix}
	for _, r := range p.Rules {
		var out domainHeaderRule
		switch r.Op {
		case trafficpolicy.OpSet:
			out = domainHeaderRule{Set: r.Name, Value: r.Value}
		case trafficpolicy.OpAdd:
			out = domainHeaderRule{Add: r.Name, Value: r.Value}
		default:
			out = domainHeaderRule{Remove: r.Name}
		}
		if r.Side == trafficpolicy.SideRequest {
			h.Request = append(h.Request, out)
		} else {
			h.Response = append(h.Response, out)
		}
	}
	if s := p.Security; s != nil {
		v := domainSecurity(*s)
		h.Security = &v
	}
	if c := p.CORS; c != nil {
		v := domainCORS(*c)
		h.CORS = &v
	}
	return h
}

func (r domainHeaderRule) opName() (string, string) {
	switch {
	case r.Set != "":
		return trafficpolicy.OpSet, r.Set
	case r.Add != "":
		return trafficpolicy.OpAdd, r.Add
	}
	return trafficpolicy.OpRemove, r.Remove
}

// redirectTargetProblem mirrors the API rule and also refuses credentials in the URL.
func redirectTargetProblem(raw string) string {
	u, err := url.Parse(raw)
	switch {
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
		return "must be an absolute http or https URL"
	case u.User != nil:
		return "must not hold credentials"
	}
	return ""
}

// buildDomain decodes a Domain document. An absent section stays out of Fields, so it is unmanaged.
func buildDomain(d *Document, r *Resource, s *issueSink, opts Options) {
	var sp struct {
		App       string           `yaml:"app"`
		Redirect  *domainRedirect  `yaml:"redirect"`
		Redirects *domainRedirects `yaml:"redirects"`
		Headers   *domainHeaders   `yaml:"headers"`
		Edge      map[string]any   `yaml:",inline"`
	}
	decodeSpec(d, &sp, s)
	r.Fields = map[string]any{"app": sp.App}
	onlyClear := func(section string, v, zero any) {
		if len(toMap(v)) != len(toMap(zero)) {
			s.at("spec."+section, "clear removes the section and cannot be combined with other fields")
		}
	}
	if v := sp.Redirect; v != nil {
		if v.Clear {
			onlyClear(sectionRedirect, v, domainRedirect{Clear: true})
		} else {
			v.To, _ = resolveLiteral("redirect_to", v.To, "spec.redirect.to", s, opts)
			if p := redirectTargetProblem(v.To); p != "" {
				s.at("spec.redirect.to", "%s", p)
			}
			if v.Status != 0 && !trafficpolicy.AliasStatuses[v.Status] {
				s.at("spec.redirect.status", "must be 301, 302, 307 or 308")
			}
		}
		r.Fields[sectionRedirect] = toMap(v.normalized())
	}
	if v := sp.Redirects; v != nil {
		if v.Clear {
			onlyClear(sectionRedirects, v, domainRedirects{Clear: true})
		} else {
			p := v.policy()
			if err := p.Validate(); err != nil {
				s.at("spec.redirects", "%v", err)
			}
		}
		r.Fields[sectionRedirects] = toMap(v.normalized())
	}
	if v := sp.Headers; v != nil {
		if v.Clear {
			if v.Request != nil || v.Response != nil || v.Security != nil || v.CORS != nil || v.HideServer || v.ForwardedPrefix != "" {
				s.at("spec.headers", "clear removes the section and cannot be combined with other fields")
			}
		} else {
			resolveHeaderValues("request", v.Request, s, opts)
			resolveHeaderValues("response", v.Response, s, opts)
			p := v.policy()
			// The control plane re-checks HSTS against the host's real certificate state.
			if err := p.Validate(trafficpolicy.LimitsFromEnv(os.Getenv), trafficpolicy.Context{Domain: d.Name, TLSReal: true}); err != nil {
				s.at("spec.headers", "%v", err)
			}
		}
		r.Fields[sectionHeaders] = toMap(v)
	}
	buildEdge(d, r, sp.Edge, s, opts)
}

// resolveHeaderValues refuses credential headers even through a variable, since plans print values.
func resolveHeaderValues(side string, rules []domainHeaderRule, s *issueSink, opts Options) {
	for i := range rules {
		path := "spec.headers." + side
		n := 0
		for _, v := range []string{rules[i].Set, rules[i].Add, rules[i].Remove} {
			if v != "" {
				n++
			}
		}
		if n != 1 {
			s.at(path, "each rule names exactly one of set, add or remove")
			continue
		}
		if rules[i].Value == "" {
			continue
		}
		_, name := rules[i].opName()
		val, ok := resolveLiteral(headerSecretKey(name), rules[i].Value, path, s, opts)
		if ok && headerLooksSecret(name, val) {
			s.at(path, "header %s looks like a credential; credentials cannot be set from files", name)
		}
		if ok {
			rules[i].Value = val
		}
	}
}

func headerSecretKey(name string) string { return strings.ReplaceAll(strings.ToUpper(name), "-", "_") }

func headerLooksSecret(name, value string) bool {
	switch strings.ToLower(name) {
	case "authorization", "proxy-authorization", "cookie", "set-cookie":
		return true
	}
	return looksSecret(headerSecretKey(name), value)
}
