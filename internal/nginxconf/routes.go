package nginxconf

import (
	"cmp"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

type limits struct {
	MaxBodyBytes int64 `yaml:"maxBodyBytes"`
}

type match struct {
	Kind string `yaml:"kind"`
	Path string `yaml:"path"`
}

type route struct {
	Match         match  `yaml:"match"`
	Action        string `yaml:"action"`
	App           string `yaml:"app"`
	StripPrefix   bool   `yaml:"stripPrefix,omitempty"`
	RewritePrefix string `yaml:"rewritePrefix,omitempty"`
}

type routes struct {
	Rules []route `yaml:"rules"`
}

const (
	matchPrefix = "prefix"
	matchExact  = "exact"
	routeTarget = "spec.routes"
)

// harmless lists what may sit next to proxy_pass without changing who can
// reach a path. Anything else keeps the location out of the document.
func harmless(name string) bool {
	// ref: ff777217c8b1
	switch name {
	case "proxy_pass", "include", "proxy_http_version", "proxy_set_header", "proxy_hide_header", "add_header",
		"client_max_body_size", "proxy_buffering", "proxy_buffers", "proxy_buffer_size", "proxy_redirect", "proxy_cache_bypass":
		return true
	}
	return platformManaged[name] || strings.HasSuffix(name, "_timeout") || strings.HasPrefix(name, "gzip")
}

// location turns a plain path with one known app into a path rule.
func (c *converter) location(d *directive, hosts []*host, names []string) {
	if len(d.args) > 0 && strings.HasPrefix(d.args[len(d.args)-1], "/.well-known/acme-challenge") {
		c.all(d, StatusPartial, "certificate challenges are answered automatically")
		return
	}
	m, ok := locationMatch(d.args)
	if !ok {
		c.all(d, StatusUnsupported, "regular expression and named locations are not imported; add a path rule under spec.routes")
		return
	}
	if restricts(d.block) {
		c.all(d, StatusUnsupported, "the path has access control, so no path rule was written")
		return
	}
	if slices.ContainsFunc(d.block, func(s *directive) bool { return !harmless(s.name) }) {
		c.all(d, StatusUnsupported, "the path does more than pass requests on, so no path rule was written")
		return
	}
	var pass *directive
	for _, s := range d.block {
		if s.name == "proxy_pass" && len(s.args) == 1 {
			pass = s
		}
	}
	if pass == nil {
		c.all(d, StatusUnsupported, "only locations with proxy_pass are imported")
		return
	}
	app, status, note := c.target(pass.args[0])
	if app == "" {
		c.all(d, StatusUnsupported, note)
		return
	}
	u, err := url.Parse(pass.args[0])
	if err != nil {
		c.all(d, StatusUnsupported, "only http addresses of a service can be imported")
		return
	}
	r := route{Match: m, Action: "app", App: app}
	if u.Path != "" {
		if m.Kind == matchExact {
			c.all(d, StatusUnsupported, "a path rewrite on an exact location is not imported")
			return
		}
		r.StripPrefix, r.RewritePrefix = true, strings.TrimSuffix(u.Path, "/")
	}
	if !c.acceptedSpec(spec{App: "probe", Routes: &routes{Rules: []route{r}}}) {
		c.all(d, StatusUnsupported, "refused by the file rules; not written")
		return
	}
	for _, h := range hosts {
		if h.spec.Routes != nil && slices.ContainsFunc(h.spec.Routes.Rules, func(o route) bool { return o.Match == r.Match && o != r }) {
			c.all(d, StatusUnsupported, "another server block already routes this path elsewhere")
			return
		}
	}
	for _, h := range hosts {
		if h.spec.Routes == nil {
			h.spec.Routes = &routes{}
		}
		if !slices.Contains(h.spec.Routes.Rules, r) {
			h.spec.Routes.Rules = append(h.spec.Routes.Rules, r)
		}
	}
	if u.Scheme == "https" {
		c.set(pass, status, routeTarget, note, names...)
	} else {
		c.set(pass, StatusMapped, routeTarget, "app "+app+" must exist in the same project; its own port is used", names...)
	}
	c.set(d, StatusPartial, routeTarget, "the longest path is tried first; check overlapping locations", names...)
	for _, s := range d.block {
		switch s.name {
		case "proxy_pass", "include":
		case "proxy_http_version":
			c.set(s, StatusMapped, "built in", "the ingress negotiates the protocol, websockets included", names...)
		default:
			c.all(s, StatusPartial, "settings of a single path are not imported")
		}
	}
}

func locationMatch(args []string) (match, bool) {
	kind, path := matchPrefix, ""
	switch {
	case len(args) == 1:
		path = args[0]
	case len(args) == 2 && args[0] == "=":
		kind, path = matchExact, args[1]
	case len(args) == 2 && args[0] == "^~":
		path = args[1]
	}
	if !strings.HasPrefix(path, "/") {
		return match{}, false
	}
	if kind == matchPrefix && path != "/" {
		path = strings.TrimSuffix(path, "/")
	}
	return match{Kind: kind, Path: path}, true
}

// sortRoutes puts exact and longer paths first, since the first match wins on the domain.
func sortRoutes(rules []route) {
	slices.SortStableFunc(rules, func(a, b route) int {
		if a.Match.Kind != b.Match.Kind {
			return cmp.Compare(a.Match.Kind, b.Match.Kind)
		}
		return cmp.Or(cmp.Compare(len(b.Match.Path), len(a.Match.Path)), cmp.Compare(a.Match.Path, b.Match.Path))
	})
}

// bodyLimit maps client_max_body_size of the server or its location /.
func (c *converter) bodyLimit(d *directive, hosts []*host, names []string) {
	size, ok := int64(0), false
	if len(d.args) == 1 {
		size, ok = parseSize(d.args[0])
	}
	switch {
	case !ok:
		c.set(d, StatusUnsupported, "", "the size could not be read")
		return
	case size == 0:
		c.set(d, StatusMapped, "built in", "no limit is the default", names...)
		return
	case slices.ContainsFunc(hosts, func(h *host) bool { return h.spec.Limits != nil && h.spec.Limits.MaxBodyBytes != size }):
		c.set(d, StatusUnsupported, "", "this host already has a different limit")
		return
	case !c.acceptedSpec(spec{App: "probe", Limits: &limits{MaxBodyBytes: size}}):
		c.set(d, StatusUnsupported, "", "refused by the file rules, a domain limit may be too small; not written")
		return
	}
	for _, h := range hosts {
		h.spec.Limits = &limits{MaxBodyBytes: size}
	}
	c.set(d, StatusMapped, "spec.limits.maxBodyBytes", "", names...)
}

// parseSize reads an nginx size such as 512, 8k, 20m or 1g.
func parseSize(s string) (int64, bool) {
	shift := 0
	switch {
	case s == "":
		return 0, false
	case strings.HasSuffix(strings.ToLower(s), "k"):
		shift = 10
	case strings.HasSuffix(strings.ToLower(s), "m"):
		shift = 20
	case strings.HasSuffix(strings.ToLower(s), "g"):
		shift = 30
	}
	if shift > 0 {
		s = s[:len(s)-1]
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 || n > (1<<62)>>shift {
		return 0, false
	}
	return n << shift, true
}
