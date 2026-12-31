package k8srelay

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Config scopes what the relay may touch. Everything not named here is denied.
type Config struct {
	Namespaces  []string // namespaces the relay may read and (with Writes) mutate
	ClusterRead bool     // opt-in read of nodes, namespaces and cluster-wide ingress lists
	Writes      bool     // off means observe only

	// Workload write scope. Zero values are the strictest setting.
	ServiceAccount           string   // the only service account pods may name; empty refuses the field
	AllowServiceAccountToken bool     // permit automountServiceAccountToken=true
	AllowedSecrets           []string // secret names pods may reference
	AllowDockerConfig        bool     // permit writing registry credential secrets
	AllowServiceExposure     bool     // permit externalIPs, ExternalName, NodePort, LoadBalancer
	IngressAnnotations       []string // extra ingress annotations beyond the built-in list
}

// Validate checks namespace names so a typo cannot widen scope.
func (c Config) Validate() error {
	for _, ns := range c.Namespaces {
		if !reDNSLabel().MatchString(ns) {
			return fmt.Errorf("k8srelay: invalid namespace %q", ns)
		}
		if strings.HasPrefix(ns, "kube-") {
			return fmt.Errorf("k8srelay: namespace %q is reserved for the cluster itself", ns)
		}
	}
	if c.ServiceAccount != "" && !reName().MatchString(c.ServiceAccount) {
		return fmt.Errorf("k8srelay: invalid service account %q", c.ServiceAccount)
	}
	for _, s := range c.AllowedSecrets {
		if !reName().MatchString(s) {
			return fmt.Errorf("k8srelay: invalid secret name %q", s)
		}
	}
	for _, a := range c.IngressAnnotations {
		if a == "" || strings.Contains(strings.ToLower(a), "snippet") {
			return fmt.Errorf("k8srelay: invalid ingress annotation %q", a)
		}
	}
	return nil
}

const managerName = "levelrail"

type op uint8

const (
	opGet op = 1 << iota
	opList
	opWatch
	opCreate
	opUpdate
	opDelete
)

const (
	opRead  = opGet | opList
	opWrite = opCreate | opUpdate | opDelete
)

type rule struct {
	group, version, resource string
	cluster                  bool
	ops                      op
	subs                     map[string]op
	exemptWrites             bool // create allowed even with Writes off (access review)
}

// The allowlist: a request must match one row exactly, case-sensitively.
var rules = []rule{
	{group: "", version: "v1", resource: "pods", ops: opRead | opWatch, subs: map[string]op{"log": opGet}},
	{group: "", version: "v1", resource: "services", ops: opRead | opWrite},
	{group: "", version: "v1", resource: "secrets", ops: opGet | opWrite},
	{group: "", version: "v1", resource: "configmaps", ops: opRead | opWrite},
	{group: "", version: "v1", resource: "events", ops: opRead | opWatch},
	{group: "apps", version: "v1", resource: "deployments", ops: opRead | opWatch | opWrite},
	{group: "apps", version: "v1", resource: "replicasets", ops: opRead},
	{group: "networking.k8s.io", version: "v1", resource: "ingresses", ops: opRead | opWrite},
	{group: "networking.k8s.io", version: "v1", resource: "ingresses", cluster: true, ops: opList},
	{group: "", version: "v1", resource: "nodes", cluster: true, ops: opRead},
	{group: "", version: "v1", resource: "namespaces", cluster: true, ops: opRead},
	{group: "authorization.k8s.io", version: "v1", resource: "selfsubjectrulesreviews", cluster: true, ops: opCreate, exemptWrites: true},
}

// Decision is what a permitted request looks like after normalization.
type Decision struct {
	Target Target
	Method string
	Verb   string
	Write  bool
	Stream bool
	Query  url.Values // sanitized, safe to forward
}

// Policy evaluates requests against a Config and Limits.
type Policy struct {
	cfg Config
	lim Limits
	ns  map[string]bool

	secrets      map[string]bool
	ingressExtra map[string]bool
}

// NewPolicy validates inputs and builds a policy.
func NewPolicy(cfg Config, lim Limits) (*Policy, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := lim.Validate(); err != nil {
		return nil, err
	}
	p := &Policy{cfg: cfg, lim: lim, ns: map[string]bool{}, secrets: keys(cfg.AllowedSecrets...), ingressExtra: keys(cfg.IngressAnnotations...)}
	for _, ns := range cfg.Namespaces {
		p.ns[ns] = true
	}
	return p, nil
}

var overrideHeaders = []string{"X-Http-Method-Override", "X-Http-Method", "X-Method-Override"}

// Check validates method, headers, path and query. Deny by default.
func (p *Policy) Check(r *http.Request) (Decision, error) {
	switch r.Method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return Decision{}, deny("method")
	}
	for _, h := range overrideHeaders {
		if len(r.Header.Values(h)) > 0 {
			return Decision{}, deny("method_override")
		}
	}
	if r.Header.Get("Upgrade") != "" || strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade") {
		return Decision{}, deny("upgrade")
	}
	if r.URL == nil || r.URL.Opaque != "" || r.URL.Fragment != "" {
		return Decision{}, deny("url_form")
	}
	if len(r.URL.RequestURI()) > p.lim.MaxURLBytes {
		return Decision{}, deny("url_too_long")
	}
	t, err := ParsePath(r.URL.EscapedPath())
	if err != nil {
		return Decision{}, err
	}
	d := Decision{Target: t, Method: r.Method}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return Decision{}, deny("query_form")
	}
	if t.NonResource {
		if r.Method != http.MethodGet || len(query) > 0 {
			return Decision{}, deny("nonresource")
		}
		d.Verb = "get"
		d.Query = url.Values{}
		return d, nil
	}
	rl := p.match(t)
	if rl == nil {
		return Decision{}, deny("not_allowed")
	}
	if rl.cluster {
		if !p.cfg.ClusterRead {
			return Decision{}, deny("cluster_read_off")
		}
	} else if !p.ns[t.Namespace] {
		return Decision{}, deny("namespace")
	}
	ops := rl.ops
	if t.Subresource != "" {
		sub, ok := rl.subs[t.Subresource]
		if !ok {
			return Decision{}, deny("subresource")
		}
		ops = sub
	}
	watch := query.Get("watch") == "true"
	switch r.Method {
	case http.MethodGet:
		switch {
		case t.Name != "":
			d.Verb = "get"
			if ops&opGet == 0 || watch {
				return Decision{}, deny("verb")
			}
		case watch:
			d.Verb, d.Stream = "watch", true
			if ops&opWatch == 0 {
				return Decision{}, deny("verb")
			}
		default:
			d.Verb = "list"
			if ops&opList == 0 {
				return Decision{}, deny("verb")
			}
		}
	case http.MethodPost:
		d.Verb, d.Write = "create", true
		if t.Name != "" || t.Subresource != "" || ops&opCreate == 0 {
			return Decision{}, deny("verb")
		}
	case http.MethodPut, http.MethodPatch:
		d.Verb, d.Write = "update", true
		if t.Name == "" || t.Subresource != "" || ops&opUpdate == 0 {
			return Decision{}, deny("verb")
		}
	case http.MethodDelete:
		d.Verb, d.Write = "delete", true
		if t.Name == "" {
			return Decision{}, deny("deletecollection")
		}
		if t.Subresource != "" || ops&opDelete == 0 {
			return Decision{}, deny("verb")
		}
	}
	if d.Write && !rl.exemptWrites && !p.cfg.Writes {
		return Decision{}, deny("writes_off")
	}
	if d.Verb == "get" && t.Subresource == "log" {
		d.Verb = "log"
	}
	q, stream, err := p.sanitizeQuery(query, d)
	if err != nil {
		return Decision{}, err
	}
	d.Query = q
	d.Stream = d.Stream || stream
	return d, nil
}

func (p *Policy) match(t Target) *rule {
	for i := range rules {
		rl := &rules[i]
		if rl.group == t.Group && rl.version == t.Version && rl.resource == t.Resource && rl.cluster == (t.Namespace == "") {
			return rl
		}
	}
	return nil
}

var (
	readParams  = map[string]bool{"labelSelector": true, "fieldSelector": true, "limit": true, "continue": true, "resourceVersion": true, "resourceVersionMatch": true, "watch": true, "allowWatchBookmarks": true, "timeoutSeconds": true}
	logParams   = map[string]bool{"container": true, "follow": true, "previous": true, "tailLines": true, "limitBytes": true, "sinceSeconds": true, "timestamps": true}
	writeParams = map[string]bool{"dryRun": true, "fieldManager": true, "gracePeriodSeconds": true, "propagationPolicy": true}
	reToken     = regexp.MustCompile(`^[A-Za-z0-9_=+/.-]*$`)
	reDigits    = regexp.MustCompile(`^[0-9]{1,18}$`)
)

func (p *Policy) sanitizeQuery(in url.Values, d Decision) (url.Values, bool, error) {
	allowed := readParams
	switch {
	case d.Write:
		allowed = writeParams
	case d.Verb == "log":
		allowed = logParams
	}
	out := url.Values{}
	for k, vs := range in {
		if !allowed[k] {
			return nil, false, deny("query_param")
		}
		if len(vs) != 1 {
			return nil, false, deny("query_duplicate")
		}
		v := vs[0]
		switch k {
		case "watch", "allowWatchBookmarks", "follow", "previous", "timestamps":
			if v != "true" && v != "false" {
				return nil, false, denyf("query_%s", strings.ToLower(k))
			}
		case "limit", "timeoutSeconds", "tailLines", "limitBytes", "sinceSeconds", "gracePeriodSeconds":
			if !reDigits.MatchString(v) {
				return nil, false, denyf("query_%s", strings.ToLower(k))
			}
		case "labelSelector", "fieldSelector":
			if len(v) > p.lim.MaxSelectorBytes || hasControl(v) {
				return nil, false, deny("query_selector")
			}
			if k == "fieldSelector" && strings.Contains(strings.ToLower(v), "metadata.namespace") {
				return nil, false, deny("query_namespace")
			}
		case "continue", "resourceVersion":
			if len(v) > p.lim.MaxSelectorBytes || !reToken.MatchString(v) {
				return nil, false, denyf("query_%s", strings.ToLower(k))
			}
		case "resourceVersionMatch":
			if v != "Exact" && v != "NotOlderThan" {
				return nil, false, deny("query_rvmatch")
			}
		case "container":
			if !reDNSLabel().MatchString(v) {
				return nil, false, deny("query_container")
			}
		case "dryRun":
			if v != "All" {
				return nil, false, deny("query_dryrun")
			}
		case "propagationPolicy":
			if v != "Foreground" && v != "Background" && v != "Orphan" {
				return nil, false, deny("query_propagation")
			}
		}
		out.Set(k, v)
	}
	stream := false
	maxLife := strconv.Itoa(int(p.lim.StreamMaxLifetime.Seconds()))
	if d.Write {
		out.Set("fieldManager", managerName)
	}
	if d.Verb == "watch" {
		out.Set("watch", "true")
		out.Set("timeoutSeconds", clampStr(out.Get("timeoutSeconds"), maxLife))
	}
	if d.Verb == "log" {
		out.Set("tailLines", clampStr(out.Get("tailLines"), strconv.Itoa(p.lim.MaxLogTailLines)))
		out.Set("limitBytes", clampStr(out.Get("limitBytes"), strconv.FormatInt(p.lim.MaxResponseBytes, 10)))
		stream = out.Get("follow") == "true"
	}
	return out, stream, nil
}

// clampStr returns the smaller of v and max (both decimal), max when v is empty.
func clampStr(v, ceiling string) string {
	if v == "" {
		return ceiling
	}
	a, _ := strconv.ParseInt(v, 10, 64)
	b, _ := strconv.ParseInt(ceiling, 10, 64)
	if a == 0 || a > b {
		return ceiling
	}
	return v
}

func hasControl(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}
