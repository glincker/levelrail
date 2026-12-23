package cloudflarehub

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Tunnel statuses the console reports.
const (
	TunnelHealthy  = "healthy"
	TunnelDegraded = "degraded"
	TunnelDown     = "down"
	TunnelInactive = "inactive"
)

// Hostname diff operations.
const (
	DiffAdd    = "add"
	DiffUpdate = "update"
	DiffRemove = "remove"
)

// ErrInvalidTunnel means a tunnel name or hostname route in a request is not usable.
var ErrInvalidTunnel = errors.New("invalid tunnel request")

// ErrTunnelConnectors means a connector is still connected and force was not set.
var ErrTunnelConnectors = errors.New("a connector is still connected to this tunnel; stop it or repeat with force")

// DNSConflictError means an unmanaged record already holds a hostname a route wants.
type DNSConflictError struct {
	Hostname string
	RecordID string
}

func (e *DNSConflictError) Error() string {
	// ref: 1954bea8ada3
	return "a DNS record Levelrail did not create already holds " + e.Hostname
}

// TunnelConnector is one cloudflared process connected to a tunnel.
type TunnelConnector struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	OriginIP string `json:"origin_ip"`
	Arch     string `json:"arch"`
	Colo     string `json:"colo"`
	OpenedAt string `json:"opened_at"`
}

// TunnelHostname is one public route of a tunnel and the state of its DNS record.
type TunnelHostname struct {
	Hostname    string `json:"hostname"`
	Service     string `json:"service"`
	Path        string `json:"path,omitempty"`
	ZoneID      string `json:"zone_id"`
	DNSRecordID string `json:"dns_record_id,omitempty"`
	CNAMEOK     bool   `json:"cname_ok"`
}

// Tunnel is the console view of one Cloudflare tunnel.
type Tunnel struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Status     string            `json:"status"`
	CreatedAt  string            `json:"created_at"`
	Managed    bool              `json:"managed"`
	Connectors []TunnelConnector `json:"connectors"`
	Hostnames  []TunnelHostname  `json:"hostnames"`
}

// TunnelRun holds the commands that start a connector. They carry the token, so a caller
// must neither log nor store them.
type TunnelRun struct {
	Docker    string `json:"docker"`
	Systemd   string `json:"systemd"`
	Levelrail string `json:"levelrail"`
	ShownOnce bool   `json:"shown_once"`
}

// HostnameRoute is a wanted route: a hostname (and optional path) sent to a service.
type HostnameRoute struct {
	Hostname string `json:"hostname"`
	Service  string `json:"service"`
	Path     string `json:"path,omitempty"`
	// Origin overrides the rule's origin settings; nil keeps what the tunnel already has.
	Origin *OriginSettings `json:"-"`
}

// OriginSettings are the origin parameters Levelrail sets on a route it creates.
type OriginSettings struct {
	ServerName  string
	HostHeader  string
	NoTLSVerify bool
}

// HostnameDiff is one change a hostname update makes to the tunnel config.
type HostnameDiff struct {
	Op       string `json:"op"`
	Hostname string `json:"hostname"`
	Service  string `json:"service"`
}

type cfTunnelFull struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
	DeletedAt string `json:"deleted_at"`
}

type cfTunnelConnector struct {
	ID      string `json:"id"`
	Arch    string `json:"arch"`
	Version string `json:"version"`
	RunAt   string `json:"run_at"`
	Conns   []struct {
		ColoName string `json:"colo_name"`
		OriginIP string `json:"origin_ip"`
		OpenedAt string `json:"opened_at"`
	} `json:"conns"`
}

type cfIngressRule struct {
	Hostname string `json:"hostname,omitempty"`
	Path     string `json:"path,omitempty"`
	Service  string `json:"service"`

	Origin *OriginSettings `json:"-"`
}

type cfTunnelConfig struct {
	Config *struct {
		Ingress []cfIngressRule `json:"ingress"`
	} `json:"config"`
}

// TunnelClient runs tunnel calls for one account.
type TunnelClient struct {
	C         *Console
	AccountID string
	// Owned answers whether Levelrail created a tunnel. Nil means nothing is managed.
	Owned Ownership
}

func (t *TunnelClient) path(tail string) string {
	return "/accounts/" + url.PathEscape(t.AccountID) + "/cfd_tunnel" + tail
}

func (t *TunnelClient) check() error {
	if t.AccountID == "" {
		return errors.New("cloudflare account id is unknown, recheck the token")
	}
	return nil
}

func (t *TunnelClient) owned(ctx context.Context, id string) (bool, error) {
	if t.Owned == nil {
		return false, nil
	}
	return t.Owned.IsOwned(ctx, KindTunnels, id)
}

func tunnelStatus(s string) string {
	switch s {
	case TunnelHealthy, TunnelDegraded, TunnelDown:
		return s
	}
	return TunnelInactive
}

func toConnectors(raw []cfTunnelConnector) []TunnelConnector {
	out := make([]TunnelConnector, 0, len(raw))
	for _, c := range raw {
		tc := TunnelConnector{ID: c.ID, Version: c.Version, Arch: c.Arch, OpenedAt: c.RunAt}
		if len(c.Conns) > 0 {
			tc.Colo, tc.OriginIP = c.Conns[0].ColoName, c.Conns[0].OriginIP
			if c.Conns[0].OpenedAt != "" {
				tc.OpenedAt = c.Conns[0].OpenedAt
			}
		}
		out = append(out, tc)
	}
	return out
}

// Connectors lists the cloudflared processes connected to a tunnel.
func (t *TunnelClient) Connectors(ctx context.Context, id string) ([]TunnelConnector, error) {
	if err := t.check(); err != nil {
		return nil, err
	}
	var raw []cfTunnelConnector
	if err := t.C.Do(ctx, http.MethodGet, t.path("/"+url.PathEscape(id)+"/connections"), nil, nil, &raw); err != nil {
		return nil, err
	}
	return toConnectors(raw), nil
}

// ingress reads the remote config rules, without the catch-all.
func (t *TunnelClient) ingress(ctx context.Context, id string) ([]cfIngressRule, error) {
	var cfg cfTunnelConfig
	if err := t.C.Do(ctx, http.MethodGet, t.path("/"+url.PathEscape(id)+"/configurations"), nil, nil, &cfg); err != nil {
		return nil, err
	}
	var rules []cfIngressRule
	if cfg.Config != nil {
		for _, r := range cfg.Config.Ingress {
			if r.Hostname != "" {
				rules = append(rules, r)
			}
		}
	}
	return rules, nil
}

// putIngress rewrites the rules only: the config is replaced whole, so everything else is read back first.
func (t *TunnelClient) putIngress(ctx context.Context, id string, rules []cfIngressRule) error {
	path := t.path("/" + url.PathEscape(id) + "/configurations")
	var cur struct {
		Config map[string]any `json:"config"`
	}
	if err := t.C.Do(ctx, http.MethodGet, path, nil, nil, &cur); err != nil {
		return err
	}
	cfg := cur.Config
	if cfg == nil {
		cfg = map[string]any{}
	}
	cfg["ingress"] = mergeIngress(cfg["ingress"], rules)
	return t.C.Do(ctx, http.MethodPut, path, nil, map[string]any{"config": cfg}, nil)
}

// mergeIngress builds the new rule list, carrying over unknown rule keys and origin settings.
func mergeIngress(current any, rules []cfIngressRule) []any {
	old := map[string]map[string]any{}
	catchAll := map[string]any{"service": "http_status:404"}
	list, _ := current.([]any)
	for _, item := range list {
		rule, ok := item.(map[string]any)
		if !ok {
			continue
		}
		host, _ := rule["hostname"].(string)
		if host == "" {
			catchAll = rule
			continue
		}
		path, _ := rule["path"].(string)
		old[routeKey(strings.ToLower(host), path)] = rule
	}
	out := make([]any, 0, len(rules)+1)
	for _, r := range rules {
		rule := maps.Clone(old[routeKey(strings.ToLower(r.Hostname), r.Path)])
		if rule == nil {
			rule = map[string]any{}
		}
		rule["hostname"], rule["service"] = r.Hostname, r.Service
		if r.Path != "" {
			rule["path"] = r.Path
		}
		if r.Origin != nil {
			rule["originRequest"] = mergeOrigin(rule["originRequest"], *r.Origin)
		}
		out = append(out, rule)
	}
	return append(out, catchAll)
}

func mergeOrigin(current any, o OriginSettings) map[string]any {
	existing, _ := current.(map[string]any)
	out := maps.Clone(existing)
	if out == nil {
		out = map[string]any{}
	}
	set := func(key string, value any, keep bool) {
		if keep {
			out[key] = value
		} else {
			delete(out, key)
		}
	}
	set("originServerName", o.ServerName, o.ServerName != "")
	set("httpHostHeader", o.HostHeader, o.HostHeader != "")
	set("noTLSVerify", true, o.NoTLSVerify)
	return out
}

// zoneFor picks the zone whose name is the longest suffix of the hostname.
func zoneFor(zones []cfZone, host string) (cfZone, bool) {
	var best cfZone
	for _, z := range zones {
		name := strings.ToLower(z.Name)
		if (host == name || strings.HasSuffix(host, "."+name)) && len(name) > len(best.Name) {
			best = z
		}
	}
	return best, best.ID != ""
}

// hostState is a route with the DNS facts the console needs: the record at the hostname and
// whether Levelrail created it.
type hostState struct {
	TunnelHostname
	record DNSRecord
	found  bool
}

func (t *TunnelClient) hostStates(ctx context.Context, id string, rules []cfIngressRule, zones []cfZone) ([]hostState, error) {
	out := make([]hostState, 0, len(rules))
	for _, r := range rules {
		hs := hostState{TunnelHostname: TunnelHostname{Hostname: r.Hostname, Service: r.Service, Path: r.Path}}
		if z, ok := zoneFor(zones, strings.ToLower(r.Hostname)); ok {
			hs.ZoneID = z.ID
			recs, err := t.recordsAt(ctx, z.ID, r.Hostname)
			if err != nil {
				return nil, err
			}
			if len(recs) > 0 {
				hs.record, hs.found = recs[0], true
				hs.DNSRecordID = recs[0].ID
				for _, rec := range recs {
					if rec.Type == "CNAME" && strings.EqualFold(rec.Content, id+tunnelCNAMESuffix) {
						hs.record, hs.DNSRecordID, hs.CNAMEOK = rec, rec.ID, true
						break
					}
				}
			}
		}
		out = append(out, hs)
	}
	return out, nil
}

func (t *TunnelClient) recordsAt(ctx context.Context, zoneID, host string) ([]DNSRecord, error) {
	raw, err := ListAll[cfDNSRecord](ctx, t.C, dnsPath(zoneID, ""), url.Values{"name": {host}})
	if err != nil {
		return nil, err
	}
	out := make([]DNSRecord, 0, len(raw))
	for _, r := range raw {
		// The name filter is exact upstream; this keeps a loose answer from matching another host.
		if strings.EqualFold(strings.TrimSuffix(r.Name, "."), host) {
			out = append(out, fromCFRecord(r))
		}
	}
	return out, nil
}

// RecordsAt lists the DNS records at one exact name.
func (t *TunnelClient) RecordsAt(ctx context.Context, zoneID, host string) ([]DNSRecord, error) {
	return t.recordsAt(ctx, zoneID, host)
}

func (t *TunnelClient) zones(ctx context.Context) ([]cfZone, error) {
	return ListAll[cfZone](ctx, t.C, "/zones", nil)
}

func (t *TunnelClient) build(ctx context.Context, raw cfTunnelFull, zones []cfZone) (Tunnel, error) {
	managed, err := t.owned(ctx, raw.ID)
	if err != nil {
		return Tunnel{}, err
	}
	conns, err := t.Connectors(ctx, raw.ID)
	if err != nil {
		return Tunnel{}, err
	}
	rules, err := t.ingress(ctx, raw.ID)
	if err != nil {
		return Tunnel{}, err
	}
	states, err := t.hostStates(ctx, raw.ID, rules, zones)
	if err != nil {
		return Tunnel{}, err
	}
	hosts := make([]TunnelHostname, 0, len(states))
	for _, s := range states {
		hosts = append(hosts, s.TunnelHostname)
	}
	return Tunnel{ID: raw.ID, Name: raw.Name, Status: tunnelStatus(raw.Status), CreatedAt: raw.CreatedAt, Managed: managed, Connectors: conns, Hostnames: hosts}, nil
}

// List returns every live tunnel of the account with connectors and routes.
func (t *TunnelClient) List(ctx context.Context) ([]Tunnel, error) {
	if err := t.check(); err != nil {
		return nil, err
	}
	raws, err := ListAll[cfTunnelFull](ctx, t.C, t.path(""), url.Values{"is_deleted": {"false"}})
	if err != nil {
		return nil, err
	}
	zones, err := t.zones(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Tunnel, 0, len(raws))
	for _, r := range raws {
		if r.DeletedAt != "" {
			continue
		}
		tun, err := t.build(ctx, r, zones)
		if err != nil {
			return nil, err
		}
		out = append(out, tun)
	}
	return out, nil
}

// Get returns one tunnel.
func (t *TunnelClient) Get(ctx context.Context, id string) (Tunnel, error) {
	if err := t.check(); err != nil {
		return Tunnel{}, err
	}
	var raw cfTunnelFull
	if err := t.C.Do(ctx, http.MethodGet, t.path("/"+url.PathEscape(id)), nil, nil, &raw); err != nil {
		return Tunnel{}, err
	}
	if raw.DeletedAt != "" {
		return Tunnel{}, ErrNotFound
	}
	zones, err := t.zones(ctx)
	if err != nil {
		return Tunnel{}, err
	}
	return t.build(ctx, raw, zones)
}

// Guard refuses a change to a tunnel Levelrail did not create.
func (t *TunnelClient) Guard(ctx context.Context, id string) error {
	return Guard(ctx, t.Owned, KindTunnels, id, "", nil, false)
}

// ValidTunnelName reports whether a name is usable for a new tunnel.
func ValidTunnelName(name string) error {
	n := strings.TrimSpace(name)
	if n == "" || len(n) > 100 || strings.ContainsAny(n, "\r\n\t") {
		return fmt.Errorf("%w: name must be 1 to 100 characters on one line", ErrInvalidTunnel)
	}
	return nil
}

// Create makes a remotely managed tunnel, records Levelrail as its owner and returns it.
func (t *TunnelClient) Create(ctx context.Context, name string) (Tunnel, error) {
	if err := t.check(); err != nil {
		return Tunnel{}, err
	}
	if err := ValidTunnelName(name); err != nil {
		return Tunnel{}, err
	}
	var raw cfTunnelFull
	if err := t.C.Do(ctx, http.MethodPost, t.path(""), nil, map[string]any{"name": strings.TrimSpace(name), "config_src": "cloudflare"}, &raw); err != nil {
		return Tunnel{}, err
	}
	if t.Owned != nil {
		if err := t.Owned.MarkOwned(ctx, KindTunnels, raw.ID); err != nil {
			return Tunnel{}, err
		}
	}
	return Tunnel{ID: raw.ID, Name: raw.Name, Status: tunnelStatus(raw.Status), CreatedAt: raw.CreatedAt, Managed: t.Owned != nil,
		Connectors: []TunnelConnector{}, Hostnames: []TunnelHostname{}}, nil
}

// Run fetches the connector token and renders the start commands around it.
func (t *TunnelClient) Run(ctx context.Context, id, name string, shownOnce bool) (TunnelRun, error) {
	if err := t.check(); err != nil {
		return TunnelRun{}, err
	}
	token, err := t.Token(ctx, id)
	if err != nil {
		return TunnelRun{}, err
	}
	return RunSnippets(name, token, shownOnce), nil
}

// Token fetches the connector token of a tunnel; it must never be logged or sent to a client.
func (t *TunnelClient) Token(ctx context.Context, id string) (string, error) {
	var token string
	err := t.C.Do(ctx, http.MethodGet, t.path("/"+url.PathEscape(id)+"/token"), nil, nil, &token)
	return token, err
}

// RunSnippets renders the three ways to start a connector. The token is single quoted so a
// shell never expands it.
func RunSnippets(name, token string, shownOnce bool) TunnelRun {
	q := "'" + strings.ReplaceAll(token, "'", `'\''`) + "'"
	return TunnelRun{
		Docker:    "docker run -d --name cloudflared-" + containerSlug(name) + " --restart unless-stopped cloudflare/cloudflared:latest tunnel --no-autoupdate run --token " + q,
		Systemd:   "sudo cloudflared service install " + q,
		Levelrail: "printf %s " + q + " | levelrail-cli cloudflare-tunnel set --token-stdin",
		ShownOnce: shownOnce,
	}
}

func containerSlug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	if s := strings.Trim(b.String(), "-"); s != "" {
		return s
	}
	return "tunnel"
}

// DeletePlan is what removing a tunnel does.
type DeletePlan struct {
	Tunnel     Tunnel      `json:"tunnel"`
	Connectors int         `json:"connectors"`
	CNAMEs     []DNSRecord `json:"cnames"`
	// CNAMEZones are the zone ids of CNAMEs, so a caller can check DNS access per zone.
	CNAMEZones []string `json:"-"`
}

// PlanDelete lists the Levelrail CNAMEs a delete removes and refuses while a connector is up.
func (t *TunnelClient) PlanDelete(ctx context.Context, id string, force bool) (DeletePlan, error) {
	tun, err := t.Get(ctx, id)
	if err != nil {
		return DeletePlan{}, err
	}
	if err := t.Guard(ctx, id); err != nil {
		return DeletePlan{}, err
	}
	if len(tun.Connectors) > 0 && !force {
		return DeletePlan{}, ErrTunnelConnectors
	}
	plan := DeletePlan{Tunnel: tun, Connectors: len(tun.Connectors), CNAMEs: []DNSRecord{}}
	rules, err := t.ingress(ctx, id)
	if err != nil {
		return DeletePlan{}, err
	}
	zones, err := t.zones(ctx)
	if err != nil {
		return DeletePlan{}, err
	}
	states, err := t.hostStates(ctx, id, rules, zones)
	if err != nil {
		return DeletePlan{}, err
	}
	seen := map[string]bool{}
	for _, s := range states {
		if s.CNAMEOK && s.record.ManagedBy != nil && !seen[s.DNSRecordID] {
			seen[s.DNSRecordID] = true
			plan.CNAMEs = append(plan.CNAMEs, s.record)
			if s.ZoneID != "" && !slices.Contains(plan.CNAMEZones, s.ZoneID) {
				plan.CNAMEZones = append(plan.CNAMEZones, s.ZoneID)
			}
		}
	}
	return plan, nil
}

// Delete removes the planned CNAMEs, drops connections when forced, then deletes the tunnel.
func (t *TunnelClient) Delete(ctx context.Context, plan DeletePlan, force bool) error {
	zones, err := t.zones(ctx)
	if err != nil {
		return err
	}
	for _, rec := range plan.CNAMEs {
		z, ok := zoneFor(zones, strings.ToLower(rec.Name))
		if !ok {
			continue
		}
		if err := t.C.DeleteDNSRecord(ctx, z.ID, rec.ID); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	id := plan.Tunnel.ID
	if force && plan.Connectors > 0 {
		if err := t.C.Do(ctx, http.MethodDelete, t.path("/"+url.PathEscape(id)+"/connections"), nil, nil, nil); err != nil {
			return err
		}
	}
	return t.C.Do(ctx, http.MethodDelete, t.path("/"+url.PathEscape(id)), nil, nil, nil)
}

var tunnelServiceSchemes = []string{"http://", "https://", "tcp://", "ssh://", "rdp://", "smb://", "unix:", "unix+tls:", "http_status:", "bastion", "hello_world"}

// NormalizeRoutes lowercases hostnames and rejects empty, duplicate or malformed routes.
func NormalizeRoutes(in []HostnameRoute) ([]HostnameRoute, error) {
	out := make([]HostnameRoute, 0, len(in))
	seen := map[string]bool{}
	for _, r := range in {
		r.Hostname = strings.ToLower(strings.TrimSpace(r.Hostname))
		r.Service, r.Path = strings.TrimSpace(r.Service), strings.TrimSpace(r.Path)
		if r.Hostname == "" || strings.ContainsAny(r.Hostname, " /:") || !strings.Contains(r.Hostname, ".") {
			return nil, fmt.Errorf("%w: %q is not a hostname", ErrInvalidTunnel, r.Hostname)
		}
		if r.Service == "" || !slices.ContainsFunc(tunnelServiceSchemes, func(s string) bool { return strings.HasPrefix(r.Service, s) }) {
			return nil, fmt.Errorf("%w: service for %s must be a URL such as http://localhost:8080", ErrInvalidTunnel, r.Hostname)
		}
		key := r.Hostname + "|" + r.Path
		if seen[key] {
			return nil, fmt.Errorf("%w: %s is listed twice", ErrInvalidTunnel, r.Hostname)
		}
		seen[key] = true
		out = append(out, r)
	}
	return out, nil
}

func routeKey(h, p string) string { return h + "|" + p }

// DiffRoutes compares the current routes with the wanted set. Output is sorted by hostname.
func DiffRoutes(cur, want []HostnameRoute) []HostnameDiff {
	have := map[string]HostnameRoute{}
	for _, r := range cur {
		have[routeKey(r.Hostname, r.Path)] = r
	}
	wanted := map[string]bool{}
	diff := []HostnameDiff{}
	for _, w := range want {
		k := routeKey(w.Hostname, w.Path)
		wanted[k] = true
		switch c, ok := have[k]; {
		case !ok:
			diff = append(diff, HostnameDiff{Op: DiffAdd, Hostname: w.Hostname, Service: w.Service})
		case c.Service != w.Service:
			diff = append(diff, HostnameDiff{Op: DiffUpdate, Hostname: w.Hostname, Service: w.Service})
		}
	}
	for _, c := range cur {
		if !wanted[routeKey(c.Hostname, c.Path)] {
			diff = append(diff, HostnameDiff{Op: DiffRemove, Hostname: c.Hostname, Service: c.Service})
		}
	}
	slices.SortFunc(diff, func(a, b HostnameDiff) int {
		if c := strings.Compare(a.Hostname, b.Hostname); c != 0 {
			return c
		}
		return strings.Compare(a.Op, b.Op)
	})
	return diff
}

// HostnamesPlan is a computed hostname update: the diff and the DNS work that goes with it.
type HostnamesPlan struct {
	Tunnel   Tunnel
	Want     []HostnameRoute
	Diff     []HostnameDiff
	Critical bool
	// createCNAME and updateCNAME need a proxied CNAME to the tunnel; dropCNAME are Levelrail CNAMEs to remove.
	createCNAME []hostState
	updateCNAME []hostState
	dropCNAME   []hostState
}

// PlanHostnames diffs the wanted routes against the tunnel. With autoCNAME it also finds a record
// that blocks a hostname and answers *DNSConflictError for one Levelrail did not create.
func (t *TunnelClient) PlanHostnames(ctx context.Context, id string, want []HostnameRoute, autoCNAME bool) (HostnamesPlan, error) {
	tun, err := t.Get(ctx, id)
	if err != nil {
		return HostnamesPlan{}, err
	}
	if err := t.Guard(ctx, id); err != nil {
		return HostnamesPlan{}, err
	}
	rules, err := t.ingress(ctx, id)
	if err != nil {
		return HostnamesPlan{}, err
	}
	cur := make([]HostnameRoute, 0, len(rules))
	for _, r := range rules {
		cur = append(cur, HostnameRoute{Hostname: strings.ToLower(r.Hostname), Service: r.Service, Path: r.Path})
	}
	plan := HostnamesPlan{Tunnel: tun, Want: want, Diff: DiffRoutes(cur, want)}
	for _, d := range plan.Diff {
		if d.Op == DiffRemove {
			plan.Critical = true
		}
	}
	if !autoCNAME {
		return plan, nil
	}
	zones, err := t.zones(ctx)
	if err != nil {
		return HostnamesPlan{}, err
	}
	wantHosts := map[string]bool{}
	for _, w := range want {
		wantHosts[w.Hostname] = true
	}
	for _, w := range want {
		if _, ok := zoneFor(zones, w.Hostname); !ok {
			return HostnamesPlan{}, fmt.Errorf("%w: no zone of this account holds %s", ErrInvalidTunnel, w.Hostname)
		}
	}
	var all []HostnameRoute
	all = append(all, want...)
	all = append(all, cur...)
	states, err := t.hostStates(ctx, id, toRules(all), zones)
	if err != nil {
		return HostnamesPlan{}, err
	}
	done := map[string]bool{}
	for _, s := range states {
		if done[s.Hostname] {
			continue
		}
		done[s.Hostname] = true
		switch {
		case !wantHosts[s.Hostname]:
			if s.CNAMEOK && s.record.ManagedBy != nil {
				plan.dropCNAME = append(plan.dropCNAME, s)
			}
		case !s.found:
			plan.createCNAME = append(plan.createCNAME, s)
		case s.CNAMEOK:
		case s.record.ManagedBy != nil && s.record.Type == "CNAME":
			plan.updateCNAME = append(plan.updateCNAME, s)
		default:
			return HostnamesPlan{}, &DNSConflictError{Hostname: s.Hostname, RecordID: s.record.ID}
		}
	}
	// Repointing a record that already exists is as sensitive as removing a hostname.
	if len(plan.updateCNAME) > 0 {
		plan.Critical = true
	}
	return plan, nil
}

// CNAMEZones lists the zone ids the plan writes CNAMEs in, so a caller can check access per zone.
func (p HostnamesPlan) CNAMEZones() []string {
	var out []string
	for _, group := range [][]hostState{p.createCNAME, p.updateCNAME, p.dropCNAME} {
		for _, s := range group {
			if s.ZoneID != "" && !slices.Contains(out, s.ZoneID) {
				out = append(out, s.ZoneID)
			}
		}
	}
	return out
}

func toRules(rs []HostnameRoute) []cfIngressRule {
	out := make([]cfIngressRule, 0, len(rs))
	for _, r := range rs {
		out = append(out, cfIngressRule{Hostname: r.Hostname, Service: r.Service, Path: r.Path, Origin: r.Origin})
	}
	return out
}

// CNAMEChanges lists the records the plan creates or rewrites, for the plan view.
func (p HostnamesPlan) CNAMEChanges() []map[string]string {
	out := []map[string]string{}
	for _, s := range p.createCNAME {
		out = append(out, map[string]string{"op": DiffAdd, "hostname": s.Hostname})
	}
	for _, s := range p.updateCNAME {
		out = append(out, map[string]string{"op": DiffUpdate, "hostname": s.Hostname})
	}
	for _, s := range p.dropCNAME {
		out = append(out, map[string]string{"op": DiffRemove, "hostname": s.Hostname})
	}
	return out
}

// ApplyHostnames writes the config, then the CNAMEs, and returns the refreshed tunnel.
func (t *TunnelClient) ApplyHostnames(ctx context.Context, plan HostnamesPlan) (Tunnel, error) {
	id := plan.Tunnel.ID
	if err := t.putIngress(ctx, id, toRules(plan.Want)); err != nil {
		return Tunnel{}, err
	}
	target := id + tunnelCNAMESuffix
	rec := func(host string) DNSRecord {
		return DNSRecord{Type: "CNAME", Name: host, Content: target, TTL: 1, Proxied: true, Comment: WithMarker("")}
	}
	for _, s := range plan.createCNAME {
		if _, err := t.C.CreateDNSRecord(ctx, s.ZoneID, rec(s.Hostname)); err != nil {
			return Tunnel{}, err
		}
	}
	for _, s := range plan.updateCNAME {
		if _, err := t.C.UpdateDNSRecord(ctx, s.ZoneID, s.record.ID, rec(s.Hostname)); err != nil {
			return Tunnel{}, err
		}
	}
	for _, s := range plan.dropCNAME {
		if err := t.C.DeleteDNSRecord(ctx, s.ZoneID, s.record.ID); err != nil && !errors.Is(err, ErrNotFound) {
			return Tunnel{}, err
		}
	}
	return t.Get(ctx, id)
}
