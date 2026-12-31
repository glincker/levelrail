package caddyconf

import (
	"bytes"
	"cmp"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/nginxconf"
)

const (
	mapped      = nginxconf.StatusMapped
	partial     = nginxconf.StatusPartial
	unsupported = nginxconf.StatusUnsupported
)

type match struct {
	Kind string `yaml:"kind"`
	Path string `yaml:"path"`
}

type route struct {
	Match       match  `yaml:"match"`
	Action      string `yaml:"action"`
	App         string `yaml:"app"`
	StripPrefix bool   `yaml:"stripPrefix,omitempty"`
}

type headerRule struct {
	Set    string `yaml:"set,omitempty"`
	Add    string `yaml:"add,omitempty"`
	Remove string `yaml:"remove,omitempty"`
	Value  string `yaml:"value,omitempty"`
}

type spec struct {
	App      string `yaml:"app"`
	Redirect *struct {
		To     string `yaml:"to"`
		Status int    `yaml:"status"`
	} `yaml:"redirect,omitempty"`
	Headers *struct {
		Response []headerRule `yaml:"response"`
	} `yaml:"headers,omitempty"`
	Limits *struct {
		MaxBodyBytes int64 `yaml:"maxBodyBytes"`
	} `yaml:"limits,omitempty"`
	Tuning *struct {
		Compression bool `yaml:"compression"`
	} `yaml:"tuning,omitempty"`
	Routes *struct {
		Rules []route `yaml:"rules"`
	} `yaml:"routes,omitempty"`
}

type document struct {
	Version  int               `yaml:"version"`
	Kind     string            `yaml:"kind"`
	Metadata map[string]string `yaml:"metadata"`
	Spec     spec              `yaml:"spec"`
}

// site is one site block, whose hosts all get the same settings.
type site struct {
	hosts  []string
	spec   spec
	opened bool
	// written tells which hosts got a document.
	written map[string]bool
}

type row struct {
	nginxconf.Row
	site *site
}

type converter struct {
	opts     nginxconf.Options
	file     string
	snippets map[string]*directive
	imports  int
	rows     []row
	warnings []string
	claimed  map[string]bool
}

// Import reads a Caddyfile and converts its sites. Options mean the same as for nginx; Prefix is unused.
func Import(target string, opts nginxconf.Options) (*nginxconf.Result, error) {
	// ref: dde30826db7d
	name, text, err := readSource(target, opts.Limits.MaxBytes)
	if err != nil {
		return nil, err
	}
	tree, err := parse(text, opts.Limits)
	if err != nil {
		return nil, err
	}
	c := &converter{opts: opts, file: name, snippets: map[string]*directive{}, claimed: map[string]bool{}}
	for _, d := range tree {
		if n, ok := snippetName(d); ok {
			c.snippets[n] = d
		}
	}
	res := &nginxconf.Result{}
	for _, d := range tree {
		_, isSnippet := snippetName(d)
		switch {
		case d.name == "":
			c.all(nil, d.block, partial, "global options are managed by the platform")
		case isSnippet:
			c.add(nil, d, partial, "", "used where it is imported")
		default:
			s, err := c.site(d)
			if err != nil {
				return nil, err
			}
			res.Files = append(res.Files, c.documents(s)...)
		}
	}
	res.Report = c.report()
	return res, nil
}

func snippetName(d *directive) (string, bool) {
	if len(d.name) > 2 && d.name[0] == '(' && d.name[len(d.name)-1] == ')' {
		return d.name[1 : len(d.name)-1], true
	}
	return "", false
}

func (c *converter) add(s *site, d *directive, status, target, note string) {
	name := d.name
	if !knownName.MatchString(name) || !known[name] {
		name = "(unrecognized)"
	}
	if _, ok := snippetName(d); ok {
		name = "(snippet)"
	}
	if d.name != "" && d.name[0] == '@' {
		name = "(matcher)"
	}
	c.rows = append(c.rows, row{Row: nginxconf.Row{File: c.file, Line: d.line, Directive: name, Status: status, Target: target, Note: note}, site: s})
}

func (c *converter) all(s *site, ds []*directive, status, note string) {
	for _, d := range ds {
		c.add(s, d, status, "", note)
		c.all(s, d.block, status, note)
	}
}

func (c *converter) drop(s *site, d *directive, note string) {
	c.all(s, []*directive{d}, unsupported, note)
}

var knownName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,40}$`)

// known holds the directive names a report may print; anything else could be a value.
var known = func() map[string]bool {
	out := map[string]bool{}
	for _, n := range strings.Fields(`site abort acme_server basic_auth basicauth bind encode error file_server forward_auth fs handle handle_errors
		handle_path header header_up header_down import intercept invoke log log_append log_skip skip_log map method metrics php_fastcgi push redir
		request_body request_header respond reverse_proxy rewrite root route templates tls tracing try_files uri vars email admin
		servers debug on_demand_tls max_size transport lb_policy health_uri to dynamic flush_interval`) {
		out[n] = true
	}
	return out
}()

var hostName = lazyre.New(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9-]{2,63}$`)

// hostOf returns the host of a site address on a standard port, or "".
func hostOf(addr string) string {
	scheme, rest, ok := strings.Cut(addr, "://")
	if !ok {
		rest = addr
	} else if scheme != "http" && scheme != "https" {
		return ""
	}
	if h, port, err := net.SplitHostPort(rest); err == nil {
		if port != "80" && port != "443" {
			return ""
		}
		rest = h
	}
	rest = strings.ToLower(rest)
	if len(rest) > 253 || !hostName.MatchString(rest) || net.ParseIP(rest) != nil {
		return ""
	}
	return rest
}

func (c *converter) site(d *directive) (*site, error) {
	s := &site{written: map[string]bool{}}
	head := *d
	head.name = "site"
	skipped := false
	for _, a := range strings.FieldsFunc(strings.Join(append([]string{d.name}, d.args...), " "), func(r rune) bool { return r == ' ' || r == ',' }) {
		h := hostOf(a)
		if h == "" || c.claimed[h] {
			skipped = true
			continue
		}
		c.claimed[h] = true
		s.hosts = append(s.hosts, h)
	}
	if len(s.hosts) == 0 {
		c.add(nil, &head, unsupported, "", "no exact host name on port 80 or 443")
		c.all(nil, d.block, unsupported, "the site has no importable host name")
		return s, nil
	}
	target := "Domain " + strings.Join(s.hosts, ", ")
	if skipped {
		c.add(s, &head, partial, target, "wildcard, repeated, port or path addresses are not imported")
	} else {
		c.add(s, &head, mapped, target, "")
	}
	body, err := c.expand(s, d.block)
	if err != nil {
		return nil, err
	}
	s.opened = s.opened || restricts(body)
	paths := map[string]match{}
	for _, sub := range body {
		if m, ok := pathMatcher(sub); ok {
			paths[sub.name] = m
		}
	}
	for _, sub := range body {
		c.inSite(s, sub, paths)
	}
	return s, nil
}

// expand replaces snippet imports with the snippet body. Files are never opened.
func (c *converter) expand(s *site, ds []*directive) ([]*directive, error) {
	var out []*directive
	for _, d := range ds {
		if d.name != "import" {
			out = append(out, d)
			continue
		}
		if c.imports++; c.imports > c.opts.Limits.MaxFiles {
			return nil, fmt.Errorf("more than %d imports", c.opts.Limits.MaxFiles)
		}
		var snip *directive
		if len(d.args) == 1 {
			snip = c.snippets[d.args[0]]
		}
		if snip == nil {
			s.opened = true
			c.drop(s, d, "only snippets of the same file without arguments are imported; the import may hold access control")
			continue
		}
		c.add(s, d, mapped, "snippet", "")
		out = append(out, snip.block...)
	}
	return out, nil
}

// restricts reports access control anywhere below. An import that could not be followed counts.
func restricts(ds []*directive) bool {
	return slices.ContainsFunc(ds, func(d *directive) bool {
		switch d.name {
		case "basic_auth", "basicauth", "forward_auth", "abort", "error", "import":
			return true
		case "respond":
			return slices.ContainsFunc(d.args, func(a string) bool { return a == "401" || a == "403" || a == "404" })
		case "client_auth":
			return true
		}
		words := append([]string{d.name}, d.args...)
		if slices.ContainsFunc(words, func(w string) bool { return w == "remote_ip" || w == "client_ip" }) {
			return true
		}
		return restricts(d.block)
	})
}

// pathMatcher reads "@name path /x", the only named matcher a path rule can express.
func pathMatcher(d *directive) (match, bool) {
	if !strings.HasPrefix(d.name, "@") || d.block != nil || len(d.args) != 2 || d.args[0] != "path" {
		return match{}, false
	}
	return pathMatch(d.args[1])
}

// pathMatch turns a Caddy path into a rule: a trailing * is a prefix, no * is exact.
func pathMatch(p string) (match, bool) {
	base, prefix := strings.CutSuffix(p, "*")
	if !strings.HasPrefix(base, "/") || strings.ContainsAny(base, "*{}") {
		return match{}, false
	}
	if !prefix {
		return match{Kind: "exact", Path: base}, true
	}
	if trimmed := strings.TrimSuffix(base, "/"); trimmed != "" {
		base = trimmed
	}
	return match{Kind: "prefix", Path: base}, true
}

// scope splits a leading matcher off args. whole means the directive covers every path.
func scope(args []string, paths map[string]match) (m match, rest []string, whole, ok bool) {
	if len(args) == 0 {
		return match{}, nil, true, true
	}
	switch first := args[0]; {
	case first == "*":
		return match{}, args[1:], true, true
	case strings.HasPrefix(first, "/"):
		m, ok = pathMatch(first)
		return m, args[1:], m.Kind == "prefix" && m.Path == "/", ok
	case strings.HasPrefix(first, "@"):
		m, ok = paths[first]
		return m, args[1:], false, ok
	}
	return match{}, args, true, true
}

func (c *converter) inSite(s *site, d *directive, paths map[string]match) {
	switch d.name {
	case "reverse_proxy":
		m, rest, whole, ok := scope(d.args, paths)
		if !ok {
			c.drop(s, d, matcherNote)
			return
		}
		c.proxy(s, d, d, m, rest, whole, false)
	case "handle", "handle_path":
		c.handle(s, d, paths)
	case "redir":
		c.redir(s, d)
	case "header":
		c.headers(s, d)
	case "encode":
		c.encode(s, d)
	case "request_body":
		c.body(s, d)
	case "tls":
		note := "certificates are issued automatically; certificate files are never read, use spec.tls with secret references for your own"
		c.all(s, []*directive{d}, partial, note)
	case "log", "log_skip", "skip_log", "log_append", "metrics", "tracing", "bind":
		c.all(s, []*directive{d}, partial, "managed by the platform")
	case "basic_auth", "basicauth", "forward_auth":
		c.drop(s, d, "access control is not imported; set spec.accessGate or spec.basicAuth before sending traffic")
	case "root", "file_server", "try_files", "php_fastcgi", "templates":
		c.drop(s, d, "file serving is not imported; consider a static site")
	default:
		if strings.HasPrefix(d.name, "@") {
			if _, ok := paths[d.name]; ok {
				c.add(s, d, mapped, "spec.routes", "")
			} else {
				c.drop(s, d, matcherNote)
			}
			return
		}
		c.drop(s, d, "no equivalent in config files")
	}
}

const matcherNote = "only path matchers with one optional trailing * are imported"

func (c *converter) handle(s *site, d *directive, paths map[string]match) {
	m, rest, whole, ok := scope(d.args, paths)
	if !ok || len(rest) > 0 {
		c.drop(s, d, matcherNote)
		return
	}
	if whole && d.name == "handle" {
		c.add(s, d, mapped, "spec", "")
		for _, sub := range d.block {
			c.inSite(s, sub, paths)
		}
		return
	}
	if restricts(d.block) || len(d.block) != 1 || d.block[0].name != "reverse_proxy" {
		c.drop(s, d, "only a path that holds a single reverse_proxy is imported, so no path rule was written")
		return
	}
	inner := d.block[0]
	if _, args, all, ok := scope(inner.args, nil); !ok || !all {
		c.drop(s, d, "a second matcher inside the path is not imported")
	} else {
		c.proxy(s, d, inner, m, args, false, d.name == "handle_path")
	}
}

var appName = lazyre.New(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func (c *converter) appFor(upstream string) (app string, overTLS bool) {
	u, err := url.Parse(upstream)
	addr := upstream
	if strings.Contains(upstream, "://") {
		if err != nil || u.User != nil || u.Host == "" || (u.Path != "" && u.Path != "/") {
			return "", false
		}
		addr = u.Host
		overTLS = u.Scheme == "https"
	}
	host := addr
	if h, _, err := net.SplitHostPort(addr); err == nil {
		host = h
	}
	for _, key := range []string{upstream, addr, host} {
		if a := c.opts.Apps[key]; key != "" && a != "" {
			return a, overTLS
		}
	}
	if host != "localhost" && net.ParseIP(host) == nil && appName.MatchString(host) {
		return host, overTLS
	}
	return "", false
}

// proxy maps one reverse_proxy. outer is the handle around it, or d itself.
func (c *converter) proxy(s *site, outer, d *directive, m match, upstreams []string, whole, strip bool) {
	apps := map[string]bool{}
	app, overTLS, note := "", false, "an app with this name must exist; its own port is used"
	for _, up := range upstreams {
		a, tls := c.appFor(up)
		app, overTLS = a, overTLS || tls
		apps[a] = true
	}
	if len(apps) != 1 || app == "" {
		if whole && !slices.ContainsFunc(s.hosts, func(h string) bool { return c.opts.Apps[h] == "" }) {
			c.all(s, []*directive{d}, partial, "app taken from --app")
			return
		}
		c.drop(s, outer, "upstreams do not resolve to one app; pass --app ADDRESS=APP")
		return
	}
	target := "spec.app: " + app
	if whole {
		if s.spec.App != "" && s.spec.App != app {
			c.drop(s, outer, "the site already sends traffic to a different app")
			return
		}
		s.spec.App = app
	} else {
		r := route{Match: m, Action: "app", App: app, StripPrefix: strip && m.Kind == "prefix"}
		probe := spec{App: "probe"}
		addRoute(&probe, r)
		if !c.accepted(probe) {
			c.drop(s, outer, "refused by the file rules; not written")
			return
		}
		if s.spec.Routes != nil && slices.ContainsFunc(s.spec.Routes.Rules, func(o route) bool { return o.Match == m }) {
			c.drop(s, outer, "the path already has a rule")
			return
		}
		addRoute(&s.spec, r)
		target = "spec.routes"
	}
	status := mapped
	if len(upstreams) > 1 || len(d.block) > 0 {
		status = partial
	}
	if overTLS {
		status, note = partial, "TLS to the upstream is not imported"
	}
	c.add(s, d, status, target, note)
	c.all(s, d.block, partial, "proxy options are not imported; see spec.tuning and LoadBalancer documents")
	if outer != d {
		c.add(s, outer, mapped, target, "")
	}
}

func addRoute(sp *spec, r route) {
	if sp.Routes == nil {
		sp.Routes = &struct {
			Rules []route `yaml:"rules"`
		}{}
	}
	sp.Routes.Rules = append(sp.Routes.Rules, r)
}

func (c *converter) redir(s *site, d *directive) {
	args := d.args
	if len(args) > 0 && args[0] == "*" {
		args = args[1:]
	}
	if len(args) == 0 || len(args) > 2 || !strings.Contains(args[0], "://") {
		c.drop(s, d, "only redirects of the whole host to a fixed address are imported")
		return
	}
	status := 302
	if len(args) == 2 {
		switch args[1] {
		case "permanent":
			status = 301
		case "temporary":
		default:
			n, err := strconv.Atoi(args[1])
			if err != nil || !slices.Contains([]int{301, 302, 307, 308}, n) {
				c.drop(s, d, "only 301, 302, 307 and 308 redirects are imported")
				return
			}
			status = n
		}
	}
	base, keeps := strings.CutSuffix(args[0], "{uri}")
	u, err := url.Parse(base)
	if err != nil || strings.ContainsAny(base, "{}") || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		c.drop(s, d, "redirect target must be a fixed http or https address without credentials or query")
		return
	}
	if s.spec.Redirect != nil || slices.Contains(s.hosts, strings.ToLower(u.Hostname())) {
		c.drop(s, d, "the redirect would loop or the site already has one")
		return
	}
	s.spec.Redirect = &struct {
		To     string `yaml:"to"`
		Status int    `yaml:"status"`
	}{To: base, Status: status}
	if keeps {
		c.add(s, d, mapped, "spec.redirect", "the request path is kept")
	} else {
		c.add(s, d, partial, "spec.redirect", "the redirect keeps the request path, which the source did not")
	}
}

var credentialHeader = regexp.MustCompile(`(?i)(auth|cookie|token|secret|passw|api-?_?key|credential|session|signature|private)`)

func (c *converter) headers(s *site, d *directive) {
	args := d.args
	if len(args) > 0 && args[0] == "*" {
		args = args[1:]
	}
	if len(args) > 0 && (strings.HasPrefix(args[0], "/") || strings.HasPrefix(args[0], "@")) {
		c.drop(s, d, "headers of a single path are not imported")
		return
	}
	if len(args) > 0 {
		c.headerRule(s, d, args)
	} else {
		c.add(s, d, mapped, "spec.headers", "")
	}
	for _, sub := range d.block {
		c.headerRule(s, sub, append([]string{sub.name}, sub.args...))
	}
}

func (c *converter) headerRule(s *site, d *directive, words []string) {
	var r headerRule
	name := words[0]
	switch {
	case len(words) == 1 && strings.HasPrefix(name, "-") && !strings.Contains(name, "*"):
		r.Remove = name[1:]
	case len(words) == 2 && strings.HasPrefix(name, "+"):
		r.Add, r.Value = name[1:], words[1]
	case len(words) == 2 && strings.IndexAny(name, "-?>") != 0:
		r.Set, r.Value = name, words[1]
	default:
		c.drop(s, d, "only setting, adding and removing a header is imported")
		return
	}
	if r.Remove == "" && (credentialHeader.MatchString(name) || strings.Contains(r.Value, "{")) {
		c.drop(s, d, "looks like a credential or is built from variables; the value was not written")
		return
	}
	probe := spec{App: "probe"}
	addHeader(&probe, r)
	if !c.accepted(probe) {
		c.drop(s, d, "refused by the file rules (reserved header, credential or invalid value); not written")
		return
	}
	if s.spec.Headers != nil && len(s.spec.Headers.Response) >= c.opts.MaxHeaderRules {
		c.drop(s, d, "the host is at its header rule limit")
		return
	}
	addHeader(&s.spec, r)
	c.add(s, d, mapped, "spec.headers.response", "")
}

func addHeader(sp *spec, r headerRule) {
	if sp.Headers == nil {
		sp.Headers = &struct {
			Response []headerRule `yaml:"response"`
		}{}
	}
	sp.Headers.Response = append(sp.Headers.Response, r)
}

func (c *converter) encode(s *site, d *directive) {
	if len(d.args) > 0 && strings.ContainsAny(d.args[0][:min(1, len(d.args[0]))], "/@") {
		c.drop(s, d, "compression of a single path is not imported")
		return
	}
	s.spec.Tuning = &struct {
		Compression bool `yaml:"compression"`
	}{Compression: true}
	c.add(s, d, mapped, "spec.tuning.compression", "")
	c.all(s, d.block, partial, "compression options are chosen by the platform")
}

func (c *converter) body(s *site, d *directive) {
	if len(d.args) > 0 || len(d.block) != 1 || d.block[0].name != "max_size" || len(d.block[0].args) != 1 {
		c.drop(s, d, "only max_size for the whole site is imported")
		return
	}
	n, ok := parseSize(d.block[0].args[0])
	if !ok {
		c.drop(s, d, "the size could not be read")
		return
	}
	probe := spec{App: "probe"}
	probe.Limits = &struct {
		MaxBodyBytes int64 `yaml:"maxBodyBytes"`
	}{MaxBodyBytes: n}
	if !c.accepted(probe) {
		c.drop(s, d, "refused by the file rules, a domain limit may be too small; not written")
		return
	}
	s.spec.Limits = probe.Limits
	c.all(s, []*directive{d}, mapped, "")
}

var sizeRe = regexp.MustCompile(`^([0-9]{1,12})\s*([kmg]?)(i?)b?$`)

// parseSize reads sizes as Caddy does: MB is decimal, MiB is binary.
func parseSize(text string) (int64, bool) {
	p := sizeRe.FindStringSubmatch(strings.ToLower(text))
	if p == nil {
		return 0, false
	}
	n, err := strconv.ParseInt(p[1], 10, 64)
	if err != nil || n == 0 {
		return 0, false
	}
	unit := int64(1000)
	if p[3] != "" {
		unit = 1024
	}
	for range strings.Index(" kmg", cmp.Or(p[2], " ")) {
		if n > (1<<62)/unit {
			return 0, false
		}
		n *= unit
	}
	return n, true
}

func render(host string, sp spec) ([]byte, error) {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	err := enc.Encode(document{Version: 1, Kind: "Domain", Metadata: map[string]string{"name": host}, Spec: sp})
	return b.Bytes(), err
}

// accepted runs one rule through the real file validator and fails closed without one.
func (c *converter) accepted(sp spec) bool {
	data, err := render("probe.example.com", sp)
	return err == nil && c.opts.Valid != nil && c.opts.Valid("probe.yaml", data)
}

func (c *converter) documents(s *site) []nginxconf.File {
	if s.spec.Routes != nil {
		slices.SortStableFunc(s.spec.Routes.Rules, func(a, b route) int {
			return cmp.Or(cmp.Compare(a.Match.Kind, b.Match.Kind), cmp.Compare(len(b.Match.Path), len(a.Match.Path)))
		})
	}
	var out []nginxconf.File
	for _, h := range s.hosts {
		sp := s.spec
		if a := c.opts.Apps[h]; a != "" {
			sp.App = a
		}
		if sp.App == "" {
			c.warnings = append(c.warnings, h+": no document written because no app is known; pass --app "+h+"=APP")
			continue
		}
		data, err := render(h, sp)
		if err != nil || c.opts.Valid == nil || !c.opts.Valid(h, data) {
			c.warnings = append(c.warnings, h+": no document written because it does not pass file validation")
			continue
		}
		if s.opened {
			data = append([]byte("# WARNING: access control in the Caddyfile was not imported.\n"), data...)
			c.warnings = append(c.warnings, h+": access control was not imported; this document would serve the host without it")
		}
		s.written[h] = true
		out = append(out, nginxconf.File{Name: h + ".yaml", Data: data})
	}
	return out
}

func (c *converter) report() nginxconf.Report {
	r := nginxconf.Report{Source: "Caddyfile", Rows: []nginxconf.Row{}, Warnings: c.warnings}
	seen := map[nginxconf.Row]bool{}
	slices.SortStableFunc(c.rows, func(a, b row) int { return cmp.Compare(a.Line, b.Line) })
	for _, x := range c.rows {
		if x.site != nil && x.Status != unsupported && len(x.site.written) == 0 {
			x.Status, x.Target, x.Note = unsupported, "", "no document was written for this host, see warnings"
		}
		if !seen[x.Row] {
			seen[x.Row] = true
			r.Rows = append(r.Rows, x.Row)
		}
	}
	return r
}
