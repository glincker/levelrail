package nginxconf

import (
	"bytes"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Options controls one import.
type Options struct {
	Limits Limits
	// Prefix is the absolute directory nginx loaded its files from.
	Prefix string
	// Apps overrides the app for a host name, upstream name or upstream address.
	Apps map[string]string
	// Valid reports whether a generated document passes file validation; nil refuses all.
	Valid func(name string, data []byte) bool
	// MaxHeaderRules caps header rules per host.
	MaxHeaderRules int
}

// File is one generated document.
type File struct {
	Name string
	Data []byte
}

// Result is the generated documents and the per directive report.
type Result struct {
	Files  []File
	Report Report
}

// Import reads a configuration file or directory and converts it.
func Import(target string, opts Options) (*Result, error) {
	// ref: 6f750facaf1d
	l, tree, err := load(target, opts.Prefix, opts.Limits)
	if err != nil {
		return nil, err
	}
	defer func() { _ = l.root.Close() }()
	c := &converter{opts: opts, out: l.includes, hosts: map[string]*host{}, upstreams: map[string]*upstream{}}
	c.collectUpstreams(tree)
	c.walk(tree, nil)
	global := restricts(tree)
	eachBlock(tree, "http", func(d *directive) { global = global || restricts(d.block) })
	for _, h := range c.hosts {
		h.openAccess = h.openAccess || global
	}
	files := c.documents()
	return &Result{Files: files, Report: c.report(tree)}, nil
}

type outcome struct {
	status, target, note string
	// hosts are the documents this outcome depends on.
	hosts []string
}

type upstream struct{ app, why string }

type header struct {
	Set    string `yaml:"set,omitempty"`
	Remove string `yaml:"remove,omitempty"`
	Value  string `yaml:"value,omitempty"`
}

type headers struct {
	Request         []header `yaml:"request,omitempty"`
	Response        []header `yaml:"response,omitempty"`
	ForwardedPrefix string   `yaml:"forwardedPrefix,omitempty"`
}

type redirect struct {
	To     string `yaml:"to"`
	Status int    `yaml:"status"`
}

type redirects struct {
	ForceHTTPS       bool `yaml:"forceHttps"`
	ForceHTTPSStatus int  `yaml:"forceHttpsStatus,omitempty"`
}

type spec struct {
	App       string     `yaml:"app"`
	Redirect  *redirect  `yaml:"redirect,omitempty"`
	Redirects *redirects `yaml:"redirects,omitempty"`
	Headers   *headers   `yaml:"headers,omitempty"`
	Limits    *limits    `yaml:"limits,omitempty"`
	Routes    *routes    `yaml:"routes,omitempty"`
}

type document struct {
	Version  int    `yaml:"version"`
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec spec `yaml:"spec"`
}

type host struct {
	name         string
	spec         spec
	openAccess   bool
	unimportable bool
}

type converter struct {
	opts      Options
	out       map[*directive]outcome
	hosts     map[string]*host
	order     []string
	upstreams map[string]*upstream
	warnings  []string
}

func (c *converter) set(d *directive, status, target, note string, hosts ...string) {
	c.out[d] = outcome{status: status, target: target, note: note, hosts: hosts}
}

// all gives a directive and everything below it the same fate.
func (c *converter) all(d *directive, status, note string) {
	if _, done := c.out[d]; !done || d.name != "include" {
		c.set(d, status, "", note)
	}
	for _, sub := range d.block {
		c.all(sub, status, note)
	}
}

func eachBlock(ds []*directive, name string, fn func(*directive)) {
	for _, d := range ds {
		if d.name == name && d.isBlk {
			fn(d)
		} else if d.name == "http" {
			eachBlock(d.block, name, fn)
		}
	}
}

var appName = lazyre.New(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// appFor derives an app from an upstream address: an override, or a bare service name.
func (c *converter) appFor(hostPort string) string {
	h := hostPort
	if only, _, err := net.SplitHostPort(hostPort); err == nil {
		h = only
	}
	if a := c.opts.Apps[hostPort]; a != "" {
		return a
	}
	if a := c.opts.Apps[h]; a != "" {
		return a
	}
	if h != "localhost" && net.ParseIP(h) == nil && appName.MatchString(h) {
		return h
	}
	return ""
}

func (c *converter) collectUpstreams(tree []*directive) {
	eachBlock(tree, "upstream", func(d *directive) {
		u := &upstream{}
		name := strings.Join(d.args, " ")
		apps := map[string]bool{}
		servers := 0
		for _, s := range d.block {
			if s.name == "server" && len(s.args) > 0 {
				servers++
				apps[c.appFor(s.args[0])] = true
			}
		}
		if a := c.opts.Apps[name]; a != "" {
			u.app = a
		} else if len(apps) == 1 {
			for a := range apps {
				u.app = a
			}
		}
		if u.app == "" {
			u.why = "upstream does not resolve to one app; pass --app UPSTREAM=APP or declare a LoadBalancer document"
			c.all(d, StatusUnsupported, u.why)
		} else {
			c.set(d, StatusPartial, "spec.app: "+u.app, "resolved to one app; balancing settings are not imported")
			for _, s := range d.block {
				switch {
				case s.name == "server" && len(s.args) == 1 && servers == 1:
					c.set(s, StatusPartial, "spec.app: "+u.app, "the app's own port is used")
				case s.name == "server":
					c.set(s, StatusUnsupported, "", "several servers or server parameters are not imported; use a LoadBalancer document")
				case s.name != "include":
					c.all(s, StatusUnsupported, "balancing settings are not imported; use a LoadBalancer document")
				}
			}
		}
		c.upstreams[name] = u
	})
}

var platformManaged = map[string]bool{
	"user": true, "worker_processes": true, "worker_connections": true, "worker_rlimit_nofile": true, "pid": true,
	"error_log": true, "access_log": true, "log_format": true, "sendfile": true, "tcp_nopush": true, "tcp_nodelay": true,
	"keepalive_timeout": true, "types_hash_max_size": true, "default_type": true, "server_tokens": true,
	"server_names_hash_bucket_size": true, "multi_accept": true, "load_module": true,
}

const bodySize = "client_max_body_size"

const platformNote = "managed by the platform; not imported"

// inherited holds the http level lists a server falls back to.
type inherited map[string][]*directive

func lists(ds []*directive, parent inherited) inherited {
	out := inherited{}
	for _, name := range []string{"add_header", "proxy_set_header", "proxy_hide_header"} {
		for _, d := range ds {
			if d.name == name {
				out[name] = append(out[name], d)
			}
		}
		if out[name] == nil {
			out[name] = parent[name]
		}
	}
	return out
}

// walk handles the main and http contexts.
func (c *converter) walk(ds []*directive, up inherited) {
	here := lists(ds, up)
	for _, d := range ds {
		switch {
		case d.name == "include":
		case d.name == "http" && d.isBlk:
			c.set(d, StatusMapped, "container", "")
			c.walk(d.block, here)
		case d.name == "server" && d.isBlk:
			c.server(d, here)
		case d.name == "upstream" && d.isBlk:
		case d.name == "events" || d.name == "types":
			c.all(d, StatusPartial, platformNote)
		case d.name == "add_header" || d.name == "proxy_set_header" || d.name == "proxy_hide_header":
			// Decided where a server inherits it.
		case platformManaged[d.name]:
			c.all(d, StatusPartial, platformNote)
		default:
			c.all(d, StatusUnsupported, unsupportedNote(d.name))
		}
	}
}

func unsupportedNote(name string) string {
	switch {
	case name == "auth_basic" || name == "auth_basic_user_file" || name == "auth_request" || name == "allow" || name == "deny":
		return "access control is not imported; set spec.accessGate, spec.basicAuth or spec.geo before sending traffic"
	case name == "root" || name == "alias" || name == "try_files" || name == "index":
		return "file serving is not imported; consider a static site"
	case name == bodySize || strings.HasSuffix(name, "_timeout") || strings.HasPrefix(name, "gzip") || strings.HasPrefix(name, "limit_"):
		return "not converted; set spec.limits, spec.tuning or spec.firewall on the domain"
	case name == "if" || name == "map" || name == "set" || name == "geo" || name == "split_clients" || name == "stream" || name == "rewrite" ||
		strings.Contains(name, "lua") || strings.HasPrefix(name, "js_") || strings.HasPrefix(name, "perl"):
		return "logic and scripting are not imported; run nginx as an app if you need it"
	}
	return "no equivalent in config files"
}

func (c *converter) host(name string) *host {
	h := c.hosts[name]
	if h == nil {
		h = &host{name: name}
		h.spec.App = c.opts.Apps[name]
		c.hosts[name] = h
		c.order = append(c.order, name)
	}
	return h
}

var hostName = lazyre.New(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9-]{2,63}$`)

func (c *converter) server(srv *directive, up inherited) {
	var names []string
	tls := false
	for _, d := range srv.block {
		switch d.name {
		case "server_name":
			var good []string
			for _, a := range d.args {
				n := strings.ToLower(a)
				if len(n) <= 253 && hostName.MatchString(n) && net.ParseIP(n) == nil {
					good = append(good, n)
				}
			}
			switch {
			case len(good) == 0:
				c.set(d, StatusUnsupported, "", "no exact host name; wildcard, regex and catch all names are not imported")
			case len(good) < len(d.args):
				c.set(d, StatusPartial, "Domain "+strings.Join(good, ", "), "wildcard, regex or invalid names are not imported", good...)
			default:
				c.set(d, StatusMapped, "Domain "+strings.Join(good, ", "), "", good...)
			}
			names = append(names, good...)
		case "listen":
			tls = tls || slices.Contains(d.args, "ssl")
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if len(names) == 0 {
		c.set(srv, StatusUnsupported, "", "server has no importable host name")
		for _, d := range srv.block {
			if d.name != "server_name" {
				c.all(d, StatusUnsupported, "server has no importable host name")
			}
		}
		return
	}
	c.set(srv, StatusMapped, "Domain "+strings.Join(names, ", "), "", names...)
	var hosts []*host
	for _, n := range names {
		h := c.host(n)
		h.openAccess = h.openAccess || restricts(srv.block)
		hosts = append(hosts, h)
	}

	var root *directive
	for _, d := range srv.block {
		if d.name == "location" && d.isBlk && isRootLocation(d.args) {
			root = d
			break
		}
	}
	here := lists(srv.block, up)
	eff := here
	if root != nil {
		eff = lists(root.block, here)
	}
	for _, d := range srv.block {
		switch {
		case d == root:
			c.set(d, StatusMapped, "spec", "", names...)
			for _, sub := range d.block {
				c.inRoot(sub, hosts, names)
			}
		case d.name == "server_name" || d.name == "include":
		case d.name == "location":
			c.location(d, hosts, names)
		case d.name == "listen":
			c.listen(d, names)
		case d.name == bodySize && root != nil && slices.ContainsFunc(root.block, func(s *directive) bool { return s.name == bodySize }):
			c.set(d, StatusPartial, "", "overridden by the same directive in location /")
		case d.name == bodySize:
			c.bodyLimit(d, hosts, names)
		case strings.HasPrefix(d.name, "ssl_"):
			c.set(d, StatusPartial, "automatic TLS", "certificates are issued automatically; certificate and key files are never read or copied", names...)
		case d.name == "return":
			c.ret(d, hosts, names, tls)
		case d.name == "add_header" || d.name == "proxy_set_header" || d.name == "proxy_hide_header":
		case platformManaged[d.name]:
			c.all(d, StatusPartial, platformNote)
		default:
			c.unsupported(d, hosts)
		}
	}
	// nginx inheritance: only the closest level that defines a list applies.
	for _, kind := range []string{"add_header", "proxy_set_header", "proxy_hide_header"} {
		for _, d := range eff[kind] {
			c.header(d, hosts, names)
		}
		var shadowed []*directive
		for _, d := range srv.block {
			if d.name == kind {
				shadowed = append(shadowed, d)
			}
		}
		for _, d := range shadowed {
			if !slices.Contains(eff[kind], d) {
				c.set(d, StatusPartial, "", "overridden by the same directive in location /")
			}
		}
	}
}

func (c *converter) unsupported(d *directive, hosts []*host) {
	if d.name == "if" && slices.ContainsFunc(d.block, func(s *directive) bool { return s.name == "return" || s.name == "deny" }) {
		for _, h := range hosts {
			h.openAccess = true
		}
	}
	c.all(d, StatusUnsupported, unsupportedNote(d.name))
}

// restricts reports access control anywhere below, including paths that are not imported.
func restricts(ds []*directive) bool {
	return slices.ContainsFunc(ds, func(d *directive) bool {
		switch d.name {
		case "auth_basic":
			return len(d.args) != 1 || d.args[0] != "off"
		case "auth_request", "allow", "deny", "auth_jwt", "ssl_verify_client", "internal":
			return true
		case "return":
			return len(d.args) > 0 && slices.Contains([]string{"401", "403", "404", "444"}, d.args[0])
		}
		return d.name != "server" && restricts(d.block)
	})
}

func isRootLocation(args []string) bool {
	return (len(args) == 1 && args[0] == "/") || (len(args) == 2 && args[0] == "^~" && args[1] == "/")
}

func (c *converter) inRoot(d *directive, hosts []*host, names []string) {
	switch d.name {
	case "include", "add_header", "proxy_set_header", "proxy_hide_header":
	case "proxy_pass":
		c.proxyPass(d, hosts, names)
	case "proxy_http_version":
		c.set(d, StatusMapped, "built in", "the ingress negotiates the protocol, websockets included", names...)
	case bodySize:
		c.bodyLimit(d, hosts, names)
	case "return":
		c.ret(d, hosts, names, false)
	default:
		c.unsupported(d, hosts)
	}
}

func (c *converter) target(raw string) (app, status, note string) {
	u, err := url.Parse(raw)
	switch {
	case strings.Contains(raw, "$"):
		return "", StatusUnsupported, "variables in proxy_pass are not imported"
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.HasPrefix(u.Host, "unix:"):
		return "", StatusUnsupported, "only http addresses of a service can be imported"
	case u.User != nil || u.RawQuery != "":
		return "", StatusUnsupported, "addresses holding credentials or a query are not imported"
	}
	if up := c.upstreams[u.Host]; up != nil {
		if up.app == "" {
			return "", StatusUnsupported, up.why
		}
		app = up.app
		if a := c.opts.Apps[u.Host]; a != "" {
			app = a
		}
	} else {
		app = c.appFor(u.Host)
	}
	switch {
	case app == "":
		return "", StatusUnsupported, "address is not a service name; pass --app ADDRESS=APP"
	case u.Scheme == "https":
		return app, StatusPartial, "TLS to the upstream is not imported"
	case u.Path != "" && u.Path != "/":
		return app, StatusPartial, "the path rewrite is not imported"
	}
	return app, StatusMapped, "an app with this name must exist; its own port is used"
}

func (c *converter) proxyPass(d *directive, hosts []*host, names []string) {
	if len(d.args) != 1 {
		c.set(d, StatusUnsupported, "", "proxy_pass takes one address")
		return
	}
	app, status, note := c.target(d.args[0])
	if app == "" {
		// A host level override still gives the domain its app.
		if slices.ContainsFunc(hosts, func(h *host) bool { return c.opts.Apps[h.name] == "" }) {
			c.set(d, status, "", note)
		} else {
			c.set(d, StatusPartial, "spec.app", "app taken from --app", names...)
		}
		return
	}
	for _, h := range hosts {
		switch {
		case c.opts.Apps[h.name] != "":
		case h.spec.App == "":
			h.spec.App = app
		case h.spec.App != app:
			c.set(d, StatusUnsupported, "", "another server block already sends this host to a different app")
			return
		}
	}
	c.set(d, status, "spec.app: "+app, note, names...)
}

func (c *converter) listen(d *directive, names []string) {
	port := ""
	if len(d.args) > 0 {
		port = d.args[0][strings.LastIndex(d.args[0], ":")+1:]
	}
	switch {
	case port != "80" && port != "443":
		c.set(d, StatusUnsupported, "", "only ports 80 and 443 are served for domains")
	case slices.Contains(d.args, "default_server") || slices.Contains(d.args, "proxy_protocol"):
		c.set(d, StatusPartial, "ingress listeners", "default server and proxy protocol flags are not imported", names...)
	case port == "443":
		c.set(d, StatusPartial, "automatic TLS", "TLS is automatic", names...)
	default:
		c.set(d, StatusMapped, "ingress listeners", "", names...)
	}
}

func (c *converter) ret(d *directive, hosts []*host, names []string, tls bool) {
	if len(d.args) != 2 {
		c.unsupported(d, hosts)
		return
	}
	status, err := strconv.Atoi(d.args[0])
	if err != nil || !slices.Contains([]int{301, 302, 307, 308}, status) {
		c.set(d, StatusUnsupported, "", "only 301, 302, 307 and 308 redirects are imported")
		return
	}
	to := d.args[1]
	base, keepsPath := strings.CutSuffix(to, "$request_uri")
	selfHTTPS := base == "https://$host" || base == "https://$server_name" || (len(names) == 1 && base == "https://"+names[0])
	if keepsPath && selfHTTPS {
		if tls {
			c.set(d, StatusUnsupported, "", "a TLS server redirecting to itself would loop")
			return
		}
		r := &redirects{ForceHTTPS: true}
		state, note := StatusMapped, ""
		switch status {
		case 301:
			r.ForceHTTPSStatus = 301
		case 302, 307:
			state, note = StatusPartial, "the HTTPS redirect is permanent (308)"
		}
		for _, h := range hosts {
			h.spec.Redirects = r
		}
		c.set(d, state, "spec.redirects.forceHttps", note, names...)
		return
	}
	u, err := url.Parse(base)
	if err != nil || strings.Contains(base, "$") || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		c.set(d, StatusUnsupported, "", "redirect target must be a fixed http or https address without credentials or query")
		return
	}
	if slices.Contains(names, strings.ToLower(u.Hostname())) {
		c.set(d, StatusUnsupported, "", "redirect to the same host would loop")
		return
	}
	for _, h := range hosts {
		if h.spec.Redirect != nil && h.spec.Redirect.To != base {
			c.set(d, StatusUnsupported, "", "this host already has a different redirect")
			return
		}
		h.spec.Redirect = &redirect{To: base, Status: status}
	}
	state, note := StatusMapped, "the request path is kept"
	if !keepsPath {
		state, note = StatusPartial, "the redirect keeps the request path, which the source did not"
	}
	c.set(d, state, "spec.redirect", note, names...)
}

var credentialHeader = regexp.MustCompile(`(?i)(auth|cookie|token|secret|passw|api-?_?key|credential|session|signature|private)`)

// accepted runs one header rule through the real file validator, secret guard included.
func (c *converter) accepted(h headers) bool {
	return c.acceptedSpec(spec{App: "probe", Headers: &h})
}

func (c *converter) acceptedSpec(sp spec) bool {
	var doc document
	doc.Version, doc.Kind, doc.Metadata.Name = 1, "Domain", "probe.example.com"
	doc.Spec = sp
	data, err := yaml.Marshal(doc)
	if err != nil {
		return false
	}
	return c.valid("probe.yaml", data)
}

// valid fails closed: without a validator nothing is written.
func (c *converter) valid(name string, data []byte) bool {
	return c.opts.Valid != nil && c.opts.Valid(name, data)
}

func (c *converter) header(d *directive, hosts []*host, names []string) {
	var side, name, value string
	args := d.args
	switch d.name {
	case "add_header":
		if len(args) < 2 || len(args) > 3 {
			c.set(d, StatusUnsupported, "", "add_header takes a name and a value")
			return
		}
		side, name, value = "response", args[0], args[1]
	case "proxy_hide_header":
		if len(args) != 1 {
			c.set(d, StatusUnsupported, "", "proxy_hide_header takes a name")
			return
		}
		side, name = "response", args[0]
	default:
		if len(args) != 2 {
			c.set(d, StatusUnsupported, "", "proxy_set_header takes a name and a value")
			return
		}
		side, name, value = "request", args[0], args[1]
		lower := strings.ToLower(name)
		builtIn := (lower == "host" && (value == "$host" || value == "$http_host")) ||
			((lower == "x-real-ip" || strings.HasPrefix(lower, "x-forwarded-")) && strings.HasPrefix(value, "$")) ||
			(lower == "upgrade" && value == "$http_upgrade") ||
			(lower == "connection" && (value == "" || value == "$connection_upgrade" || strings.EqualFold(value, "upgrade")))
		if builtIn {
			c.set(d, StatusMapped, "built in", "the ingress already does this", names...)
			return
		}
		if lower == "x-forwarded-prefix" {
			c.apply(d, hosts, names, headers{ForwardedPrefix: value}, "spec.headers.forwardedPrefix", "")
			return
		}
	}
	if d.name != "proxy_hide_header" && credentialHeader.MatchString(name) {
		c.set(d, StatusUnsupported, "", "looks like a credential; the value was not written, give it to the app as a secret")
		return
	}
	if strings.Contains(value, "$") {
		c.set(d, StatusUnsupported, "", "values built from variables are not imported")
		return
	}
	rule := header{Set: name, Value: value}
	if value == "" {
		rule = header{Remove: name}
	}
	h := headers{}
	if side == "request" {
		h.Request = []header{rule}
	} else {
		h.Response = []header{rule}
	}
	note := ""
	if d.name == "add_header" {
		note = "the header replaces the app's value and is set on every status"
	}
	c.apply(d, hosts, names, h, "spec.headers."+side, note)
}

func (c *converter) apply(d *directive, hosts []*host, names []string, add headers, target, note string) {
	limit := c.opts.MaxHeaderRules
	if slices.ContainsFunc(hosts, func(h *host) bool {
		return h.spec.Headers != nil && len(h.spec.Headers.Request)+len(h.spec.Headers.Response) >= limit
	}) {
		c.set(d, StatusUnsupported, "", "the host is at its header rule limit")
		return
	}
	if !c.accepted(add) {
		c.set(d, StatusUnsupported, "", "refused by the file rules (reserved header, credential or invalid value); not written")
		return
	}
	for _, h := range hosts {
		if h.spec.Headers == nil {
			h.spec.Headers = &headers{}
		}
		cur := h.spec.Headers
		var ok1, ok2 bool
		cur.Request, ok1 = merge(cur.Request, add.Request)
		cur.Response, ok2 = merge(cur.Response, add.Response)
		if !ok1 || !ok2 {
			c.set(d, StatusUnsupported, "", "this host already sets the header to something else")
			return
		}
		if add.ForwardedPrefix != "" {
			cur.ForwardedPrefix = add.ForwardedPrefix
		}
	}
	c.set(d, StatusMapped, target, note, names...)
}

func merge(have, add []header) ([]header, bool) {
	for _, a := range add {
		i := slices.IndexFunc(have, func(h header) bool { return strings.EqualFold(h.Set+h.Remove, a.Set+a.Remove) })
		switch {
		case i < 0:
			have = append(have, a)
		case have[i].Value != a.Value:
			return have, false
		}
	}
	return have, true
}

func (c *converter) documents() []File {
	var out []File
	slices.Sort(c.order)
	for _, name := range c.order {
		h := c.hosts[name]
		if h.spec.App == "" {
			h.unimportable = true
			c.warnings = append(c.warnings, name+": no document written because no app is known; pass --app "+name+"=APP")
			continue
		}
		if h.spec.Routes != nil {
			sortRoutes(h.spec.Routes.Rules)
		}
		var doc document
		doc.Version, doc.Kind, doc.Metadata.Name, doc.Spec = 1, "Domain", name, h.spec
		var b bytes.Buffer
		if h.openAccess {
			b.WriteString("# WARNING: access control in the nginx source was not imported.\n")
			c.warnings = append(c.warnings, name+": access control was not imported; this document would serve the host without it")
		}
		enc := yaml.NewEncoder(&b)
		enc.SetIndent(2)
		if err := enc.Encode(doc); err != nil || !c.valid(name, b.Bytes()) {
			h.unimportable = true
			c.warnings = append(c.warnings, name+": no document written because it does not pass file validation (check app names and header limits)")
			continue
		}
		out = append(out, File{Name: name + ".yaml", Data: b.Bytes()})
	}
	return out
}

// report walks the whole tree so a directive without a decision still gets a row.
func (c *converter) report(tree []*directive) Report {
	r := Report{Rows: []Row{}, Warnings: c.warnings}
	seen := map[Row]bool{}
	var walk func([]*directive)
	walk = func(ds []*directive) {
		for _, d := range ds {
			o, ok := c.out[d]
			if !ok {
				o = outcome{status: StatusUnsupported, note: unsupportedNote(d.name)}
			}
			lost := 0
			for _, n := range o.hosts {
				if h := c.hosts[n]; h == nil || h.unimportable {
					lost++
				}
			}
			switch {
			case lost > 0 && lost == len(o.hosts):
				o.status, o.target, o.note = StatusUnsupported, "", "no document was written for this host, see warnings"
			case lost > 0:
				o.status, o.note = StatusPartial, "some host names got no document, see warnings"
			}
			row := Row{File: clean(d.file), Line: d.line, Directive: safeName(d.name), Status: o.status, Target: clean(o.target), Note: clean(o.note)}
			if !seen[row] {
				seen[row] = true
				r.Rows = append(r.Rows, row)
			}
			if d.name == "map" || d.name == "geo" || d.name == "split_clients" || d.name == "types" {
				// Entries are data, possibly keys, so their text is never echoed.
				for _, e := range d.block {
					row := Row{File: clean(e.file), Line: e.line, Directive: "(" + d.name + " entry)", Status: o.status, Note: o.note}
					if !seen[row] {
						seen[row] = true
						r.Rows = append(r.Rows, row)
					}
				}
				continue
			}
			walk(d.block)
		}
	}
	walk(tree)
	return r
}
