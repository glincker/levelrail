package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	attachTargetServerIP = "server_ip"
	attachTargetTunnel   = "tunnel"
	attachTargetCustom   = "custom"

	attachBodyLimit = 1 << 14
	// tunnelCNAMESuffix is the host every Cloudflare tunnel answers on.
	tunnelCNAMESuffix = ".cfargotunnel.com"
	// attachTunnelService is where the connector reaches Levelrail's own ingress unless the caller names another.
	attachTunnelService = "http://localhost:80"
)

type domainAttachRequest struct {
	AppID        string `json:"app_id"`
	Hostname     string `json:"hostname"`
	Target       string `json:"target"`
	CustomTarget string `json:"custom_target"`
	TunnelID     string `json:"tunnel_id"`
	Service      string `json:"service"`
	Proxied      *bool  `json:"proxied"`
	DryRun       bool   `json:"dry_run"`
}

type domainAttachStep struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type domainAttachRecord struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Proxied *bool  `json:"proxied,omitempty"`
}

type domainAttachTunnelRoute struct {
	TunnelID string `json:"tunnel_id"`
	Hostname string `json:"hostname"`
	Service  string `json:"service"`

	Origin *cloudflarehub.OriginSettings `json:"-"`
}

type domainAttachResponse struct {
	Hostname    string                   `json:"hostname"`
	AppID       string                   `json:"app_id"`
	ZoneID      string                   `json:"zone_id,omitempty"`
	Zone        string                   `json:"zone,omitempty"`
	Manual      bool                     `json:"manual"`
	DryRun      bool                     `json:"dry_run"`
	Record      *domainAttachRecord      `json:"record,omitempty"`
	Records     []domainAttachRecord     `json:"records,omitempty"`
	TunnelRoute *domainAttachTunnelRoute `json:"tunnel_route"`
	Steps       []domainAttachStep       `json:"steps"`
	Status      string                   `json:"status"`
}

// requireAppWrite is the per-app AbilityWrite gate for routes whose app comes from the body.
func (rt *Router) requireAppWrite(w http.ResponseWriter, r *http.Request, app string) bool {
	// ref: cc0969a0e40b
	pt, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: domains: resolve caller", err)
		return false
	}
	policies, err := rt.principalPolicies(r.Context(), pt, pid)
	if err != nil {
		rt.internalError(w, "api: domains: policy lookup", err)
		return false
	}
	allowed, hidden, err := rt.authorizeResourceInEnvironment(r.Context(), pt, pid, abilities, policies, AbilityWrite, "app:"+app)
	switch {
	case err != nil:
		rt.internalError(w, "api: domains: authorize app", err)
	case hidden:
		writeCloudflareError(w, http.StatusNotFound, "app_not_found", "app not found")
	case !allowed:
		writeCloudflareError(w, http.StatusForbidden, "forbidden", "you may not change this app")
	default:
		return true
	}
	return false
}

// requireCloudflareGrant checks one hub write action on a scope the way requireCloudflareAccess does.
func (rt *Router) requireCloudflareGrant(w http.ResponseWriter, r *http.Request, action string, scope store.CloudflareScope) bool {
	pt, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: domains: resolve caller", err)
		return false
	}
	in := cloudflareAuthzInput{Action: action, Scope: scope, Now: time.Now().UTC(), Root: hasAbility(abilities, AbilityRoot)}
	ability := cloudflareActionAbility(action)
	if in.Denied, err = rt.cloudflareDenied(r.Context(), pt, pid, ability, scope); err != nil {
		rt.internalError(w, "api: domains: policy lookup", err)
		return false
	}
	if !in.Root && !in.Denied {
		if pt == store.PrincipalTypeToken && !hasAbility(abilities, ability) {
			writeCloudflareMissingGrant(w, action)
			return false
		}
		if db, ok := rt.cloudflareGrantStore(); ok {
			if in.Grants, err = rt.cloudflareGrantsFor(r.Context(), db, pt, pid); err != nil {
				rt.internalError(w, "api: domains: load grants", err)
				return false
			}
		}
	}
	switch d := authorizeCloudflare(in); {
	case d.Denied:
		writeCloudflareError(w, http.StatusForbidden, "forbidden", "an access policy denies this change")
	case !d.Allowed:
		writeCloudflareMissingGrant(w, action)
	default:
		return true
	}
	return false
}

// editAppDomainsInternal runs handleEditAppDomains itself so validation, events and the cert flow stay in one place.
func (rt *Router) editAppDomainsInternal(r *http.Request, app string, body map[string]any) (int, string) {
	raw, _ := json.Marshal(body)
	req := r.Clone(r.Context())
	req.Body = io.NopCloser(bytes.NewReader(raw))
	req.ContentLength = int64(len(raw))
	req.SetPathValue("name", app)
	buf := &overviewBufferedResponse{header: http.Header{}, status: http.StatusOK}
	rt.handleEditAppDomains(buf, req)
	var out struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(buf.body.Bytes(), &out)
	return buf.status, out.Error
}

// attachDomainOwner returns the app that already serves host, if any.
func (rt *Router) attachDomainOwner(ctx context.Context, host string) (string, error) {
	all, err := rt.domains.ListServiceDomains(ctx)
	if err != nil {
		return "", err
	}
	for _, d := range all {
		if strings.EqualFold(d.Domain, host) {
			return d.ServiceName, nil
		}
	}
	return "", nil
}

func recordTypeFor(content string) string {
	if a, err := netip.ParseAddr(content); err == nil {
		if a.Is4() {
			return "A"
		}
		return "AAAA"
	}
	return "CNAME"
}

func validAttachHostTarget(v string) bool {
	if _, err := netip.ParseAddr(v); err == nil {
		return true
	}
	_, err := spec.ValidateAppDomain(v)
	return err == nil
}

func (rt *Router) attachDecode(w http.ResponseWriter, r *http.Request) (domainAttachRequest, bool) {
	req, ok := decodeJSON[domainAttachRequest](w, r, attachBodyLimit)
	if !ok {
		return req, false
	}
	host, err := spec.ValidateAppDomain(strings.TrimSpace(req.Hostname))
	if err != nil || strings.HasPrefix(host, "*.") || !strings.Contains(host, ".") {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_hostname", "hostname must be a plain domain name such as api.example.com")
		return req, false
	}
	req.Hostname = host
	req.AppID = strings.TrimSpace(req.AppID)
	if req.AppID == "" {
		writeCloudflareError(w, http.StatusNotFound, "app_not_found", "app_id is required")
		return req, false
	}
	switch req.Target {
	case "":
		req.Target = attachTargetServerIP
	case attachTargetServerIP, attachTargetTunnel:
	case attachTargetCustom:
		req.CustomTarget = strings.TrimSpace(req.CustomTarget)
		if !validAttachHostTarget(req.CustomTarget) {
			writeCloudflareError(w, http.StatusBadRequest, "invalid_target", "custom_target must be an IP address or a hostname")
			return req, false
		}
	default:
		writeCloudflareError(w, http.StatusBadRequest, "invalid_target", "target must be server_ip, tunnel or custom")
		return req, false
	}
	return req, true
}

// attachContent resolves the record content for the non-tunnel targets.
func (rt *Router) attachContent(ctx context.Context, req domainAttachRequest) (string, bool) {
	if req.Target == attachTargetCustom {
		return req.CustomTarget, true
	}
	ip := rt.attachServerIP(ctx)
	return ip, ip != ""
}

// attachServerIP is the address visitors can reach: the operator's override,
// else a public one of this server, IPv4 first. The dashboard host is not
// looked up, since it may answer with a proxy's addresses.
func (rt *Router) attachServerIP(ctx context.Context) string {
	if ips := rt.serverAddressOverrideIPs(ctx); len(ips) > 0 {
		return ips[0]
	}
	var v6 string
	for _, raw := range append(slices.Clone(rt.probedPublicIPs(ctx)), rt.publicHost) {
		ip, err := netip.ParseAddr(raw)
		if err != nil || !ciPublicAddr(ip) {
			continue
		}
		if ip.Unmap().Is4() {
			return ip.Unmap().String()
		}
		if v6 == "" {
			v6 = ip.String()
		}
	}
	return v6
}

// handleAttachDomain points a hostname at an app in one step: DNS record, tunnel route, app domain and certificate.
func (rt *Router) handleAttachDomain(w http.ResponseWriter, r *http.Request) {
	req, ok := rt.attachDecode(w, r)
	if !ok || !rt.requireAppWrite(w, r, req.AppID) {
		return
	}
	ctx := r.Context()
	if _, err := rt.apps.GetDesiredService(ctx, req.AppID); err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			writeCloudflareError(w, http.StatusNotFound, "app_not_found", "app not found")
			return
		}
		rt.internalError(w, "api: attach domain: load app", err)
		return
	}
	if owner, err := rt.attachDomainOwner(ctx, req.Hostname); err != nil {
		rt.internalError(w, "api: attach domain: list domains", err)
		return
	} else if owner != "" && owner != req.AppID {
		writeCloudflareError(w, http.StatusConflict, "domain_in_use", "another app already serves this hostname")
		return
	}
	zone, inCF, err := rt.cloudflareZoneFor(r, req.Hostname)
	if err != nil {
		rt.internalError(w, "api: attach domain: cloudflare visibility", err)
		return
	}
	if !inCF {
		rt.attachManual(w, r, req)
		return
	}
	rt.attachCloudflare(w, r, req, zone)
}

// attachManual answers the records the caller must create by hand when the zone is not in Cloudflare.
func (rt *Router) attachManual(w http.ResponseWriter, r *http.Request, req domainAttachRequest) {
	resp := domainAttachResponse{Hostname: req.Hostname, AppID: req.AppID, Manual: true, DryRun: req.DryRun, Status: "planned",
		Steps: []domainAttachStep{{ID: "resolve_zone", Status: "skipped", Detail: "the zone is not in a connected Cloudflare account, or its data is still loading"}}}
	if req.Target != attachTargetTunnel {
		if content, ok := rt.attachContent(r.Context(), req); ok {
			resp.Records = []domainAttachRecord{{Type: recordTypeFor(content), Name: req.Hostname, Content: content}}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) attachCloudflare(w http.ResponseWriter, r *http.Request, req domainAttachRequest, zone cloudflarehub.Zone) {
	ctx := r.Context()
	if !rt.requireCloudflareGrant(w, r, store.CloudflareActionDNSWrite, store.CloudflareScope{Zone: zone.ID, Area: "dns"}) {
		return
	}
	tunnel := req.Target == attachTargetTunnel
	if tunnel && !rt.requireCloudflareGrant(w, r, store.CloudflareActionTunnelsWrite, cloudflareTunnelsScope(r)) {
		return
	}
	c, ok := rt.cloudflareConsoleFor(w, r, cloudflarehub.FeatureDNS, req.Hostname)
	if !ok {
		return
	}
	zref := cloudflarehub.ZoneRef{ID: zone.ID, Name: zone.Name}
	rec := cloudflarehub.DNSRecord{Name: req.Hostname, TTL: 1}
	var route *domainAttachTunnelRoute
	var tc *cloudflarehub.TunnelClient
	var tun cloudflarehub.Tunnel
	if tunnel {
		if tc, ok = rt.cloudflareTunnelClientFor(w, r, req.Hostname, false); !ok {
			return
		}
		defer lockTunnelWrites()()
		if tun, ok = rt.pickAttachTunnel(w, r, tc, req.TunnelID); !ok {
			return
		}
		svc := strings.TrimSpace(req.Service)
		if svc == "" {
			svc = attachTunnelService
		}
		route = &domainAttachTunnelRoute{TunnelID: tun.ID, Hostname: req.Hostname, Service: svc}
		rec.Type, rec.Content, rec.Proxied = "CNAME", tun.ID+tunnelCNAMESuffix, true
	} else {
		content, found := rt.attachContent(ctx, req)
		if !found {
			writeCloudflareError(w, http.StatusBadRequest, "invalid_target", "the server public address is unknown, pass target custom")
			return
		}
		rec.Type, rec.Content = recordTypeFor(content), content
		rec.Proxied = req.Proxied != nil && *req.Proxied
	}
	rec, err := cloudflarehub.NormalizeDNSRecord(zone.Name, rec)
	if err != nil {
		rt.cloudflareDNSError(w, "api: attach domain: normalize record", err)
		return
	}
	rec.Comment = cloudflarehub.WithMarker(rec.Comment)
	if !rt.attachNoClash(w, r, c, zref, rec) {
		return
	}
	resp := domainAttachResponse{Hostname: req.Hostname, AppID: req.AppID, ZoneID: zone.ID, Zone: zone.Name, DryRun: req.DryRun, TunnelRoute: route, Status: "planned",
		Record: &domainAttachRecord{Type: rec.Type, Name: rec.Name, Content: rec.Content, Proxied: &rec.Proxied},
		Steps:  []domainAttachStep{{ID: "resolve_zone", Status: "done", Detail: zone.Name}}}
	status := "planned"
	if req.DryRun {
		resp.Steps = append(resp.Steps, domainAttachStep{ID: "dns_record", Status: status}, domainAttachStep{ID: "app_domain", Status: status}, domainAttachStep{ID: "cert", Status: status})
		if tunnel {
			resp.Steps = slices.Insert(resp.Steps, 1, domainAttachStep{ID: "tunnel_route", Status: status})
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if tunnel {
		step, ok := rt.attachTunnelRoute(w, r, tc, tun, *route)
		if !ok {
			return
		}
		resp.Steps = append(resp.Steps, step)
	}
	if errs := rt.applyCloudflareDNSPlan(r, c, zref, cloudflarehub.DNSPlan{Create: []cloudflarehub.DNSRecord{rec}, Update: []cloudflarehub.DNSChange{}, Delete: []cloudflarehub.DNSRecord{}}); len(errs) > 0 {
		resp.Steps = append(resp.Steps, domainAttachStep{ID: "dns_record", Status: "failed", Detail: errs[0].Error})
		resp.Status = "planned"
		writeJSON(w, http.StatusBadGateway, resp)
		return
	}
	cloudflareHubLayer.invalidateTree(hubAPIBase + "/zones/" + zone.ID + "/dns")
	resp.Steps = append(resp.Steps, domainAttachStep{ID: "dns_record", Status: "done"})
	resp.Status = "record_created"
	code, msg := rt.editAppDomainsInternal(r, req.AppID, map[string]any{"add": []string{req.Hostname}, "dns": dnsModeOff})
	if code != http.StatusOK {
		detail := msg
		if code >= http.StatusInternalServerError {
			detail = "The DNS record was created, but the domain was not added to the app. Add the domain again from the app's domain settings."
		}
		resp.Steps = append(resp.Steps, domainAttachStep{ID: "app_domain", Status: "failed", Detail: detail})
		if code == http.StatusConflict {
			writeCloudflareError(w, code, "domain_in_use", msg)
			return
		}
		writeJSON(w, code, resp)
		return
	}
	resp.Steps = append(resp.Steps, domainAttachStep{ID: "app_domain", Status: "done"}, domainAttachStep{ID: "cert", Status: "planned", Detail: "the certificate is requested once the record resolves"})
	resp.Status = "cert_pending"
	writeJSON(w, http.StatusCreated, resp)
}

// attachNoClash is the editor's clash check with the attach error code.
func (rt *Router) attachNoClash(w http.ResponseWriter, r *http.Request, c *cloudflarehub.Console, z cloudflarehub.ZoneRef, rec cloudflarehub.DNSRecord) bool {
	buf := &overviewBufferedResponse{header: http.Header{}, status: http.StatusOK}
	if rt.cloudflareDNSNoClash(buf, r, c, z, rec) {
		return true
	}
	if buf.status == http.StatusConflict {
		writeCloudflareDNSConflict(w, "dns_record_exists", "a record with this name already exists in the zone, or a CNAME would share its name with another record")
		return false
	}
	for k, v := range buf.header {
		w.Header()[k] = v
	}
	w.WriteHeader(buf.status)
	_, _ = w.Write(buf.body.Bytes())
	return false
}

// pickAttachTunnel finds the named tunnel, or the only one when none is named.
func (rt *Router) pickAttachTunnel(w http.ResponseWriter, r *http.Request, tc *cloudflarehub.TunnelClient, id string) (cloudflarehub.Tunnel, bool) {
	all, err := tc.List(r.Context())
	if err != nil {
		rt.cloudflareTunnelError(w, "api: attach domain: list tunnels", err)
		return cloudflarehub.Tunnel{}, false
	}
	for _, t := range all {
		if (id != "" && t.ID == id) || (id == "" && len(all) == 1) {
			return t, true
		}
	}
	writeCloudflareError(w, http.StatusBadRequest, "invalid_target", "tunnel_id names no tunnel in the account, pass one of them")
	return cloudflarehub.Tunnel{}, false
}

// attachTunnelRoute adds the public hostname through the same plan and apply steps as the tunnel hostnames route.
func (rt *Router) attachTunnelRoute(w http.ResponseWriter, r *http.Request, tc *cloudflarehub.TunnelClient, tun cloudflarehub.Tunnel, route domainAttachTunnelRoute) (domainAttachStep, bool) {
	want := make([]cloudflarehub.HostnameRoute, 0, len(tun.Hostnames)+1)
	for _, h := range tun.Hostnames {
		if !strings.EqualFold(h.Hostname, route.Hostname) {
			want = append(want, cloudflarehub.HostnameRoute{Hostname: h.Hostname, Service: h.Service, Path: h.Path})
		}
	}
	want, err := cloudflarehub.NormalizeRoutes(append(want, cloudflarehub.HostnameRoute{Hostname: route.Hostname, Service: route.Service, Origin: route.Origin}))
	if err != nil {
		rt.cloudflareTunnelError(w, "api: attach domain: normalize routes", err)
		return domainAttachStep{}, false
	}
	plan, err := tc.PlanHostnames(r.Context(), tun.ID, want, false)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: attach domain: plan tunnel hostnames", err)
		return domainAttachStep{}, false
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, plan.Critical, cloudflareTunnelHostnamesReason) {
		return domainAttachStep{}, false
	}
	_, err = tc.ApplyHostnames(r.Context(), plan)
	rt.auditCloudflareTunnel(r, "cloudflare.tunnel.hostnames", plan.Tunnel.ID, plan.Tunnel.Name, err)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: attach domain: apply tunnel hostnames", err)
		return domainAttachStep{}, false
	}
	hubInvTunnels(r, cloudflareHubLayer)
	return domainAttachStep{ID: "tunnel_route", Status: "done", Detail: tun.Name}, true
}

type domainDetachRequest struct {
	AppID     string `json:"app_id"`
	Hostname  string `json:"hostname"`
	RemoveDNS bool   `json:"remove_dns"`
	Force     bool   `json:"force"`
	DryRun    bool   `json:"dry_run"`
}

type domainDetachDNS struct {
	Planned []cloudflarehub.DNSRecord `json:"planned"`
	Removed []cloudflarehub.DNSRecord `json:"removed"`
}

type domainDetachResponse struct {
	Hostname      string             `json:"hostname"`
	RemovedDomain bool               `json:"removed_domain"`
	DNS           *domainDetachDNS   `json:"dns"`
	Steps         []domainAttachStep `json:"steps"`
	Status        string             `json:"status"`
}

// detachPlan lists the records to delete: tagged ones, or every match when forced.
func detachPlan(existing []cloudflarehub.DNSRecord, host string, force bool) (del []cloudflarehub.DNSRecord, unmanaged int) {
	for _, rec := range existing {
		if !strings.EqualFold(rec.Name, host) || !slices.Contains([]string{"A", "AAAA", "CNAME"}, rec.Type) {
			continue
		}
		if rec.ManagedBy != nil || force {
			del = append(del, rec)
		} else {
			unmanaged++
		}
	}
	return del, unmanaged
}

// handleDetachDomain removes a hostname from an app and, when asked, the DNS records Levelrail created for it.
func (rt *Router) handleDetachDomain(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[domainDetachRequest](w, r, attachBodyLimit)
	if !ok {
		return
	}
	host, err := spec.ValidateAppDomain(strings.TrimSpace(req.Hostname))
	if err != nil {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_hostname", "hostname must be a plain domain name")
		return
	}
	req.Hostname, req.AppID = host, strings.TrimSpace(req.AppID)
	if !rt.requireAppWrite(w, r, req.AppID) {
		return
	}
	force := req.Force || r.URL.Query().Get("force") == "true"
	dry := wantsDryRun(r, req.DryRun)
	resp := domainDetachResponse{Hostname: host, Steps: []domainAttachStep{}, Status: "planned"}
	var (
		c    *cloudflarehub.Console
		zref cloudflarehub.ZoneRef
		del  []cloudflarehub.DNSRecord
	)
	if req.RemoveDNS {
		var proceed bool
		if c, zref, del, proceed = rt.detachDNSPlan(w, r, host, force, dry, &resp); !proceed {
			return
		}
	}
	if dry {
		resp.Steps = append(resp.Steps, domainAttachStep{ID: "app_domain", Status: "planned"})
		writeJSON(w, http.StatusOK, resp)
		return
	}
	code, msg := rt.editAppDomainsInternal(r, req.AppID, map[string]any{"remove": []string{host}, "dns": dnsModeOff})
	switch code {
	case http.StatusOK:
		resp.RemovedDomain = true
		resp.Steps = append(resp.Steps, domainAttachStep{ID: "app_domain", Status: "done"})
	case http.StatusNotFound:
		writeCloudflareError(w, code, "app_not_found", msg)
		return
	default:
		resp.Steps = append(resp.Steps, domainAttachStep{ID: "app_domain", Status: "skipped", Detail: msg})
	}
	if c != nil && len(del) > 0 {
		if errs := rt.applyCloudflareDNSPlan(r, c, zref, cloudflarehub.DNSPlan{Create: []cloudflarehub.DNSRecord{}, Update: []cloudflarehub.DNSChange{}, Delete: del}); len(errs) > 0 {
			resp.Steps = append(resp.Steps, domainAttachStep{ID: "dns_record", Status: "failed", Detail: errs[0].Error})
			writeJSON(w, http.StatusBadGateway, resp)
			return
		}
		cloudflareHubLayer.invalidateTree(hubAPIBase + "/zones/" + zref.ID + "/dns")
		resp.DNS.Removed = del
		resp.Steps = append(resp.Steps, domainAttachStep{ID: "dns_record", Status: "done"})
	}
	resp.Status = "detached"
	writeJSON(w, http.StatusOK, resp)
}

// detachDNSPlan resolves the zone and the records to remove; false means an answer was written.
func (rt *Router) detachDNSPlan(w http.ResponseWriter, r *http.Request, host string, force, dry bool, resp *domainDetachResponse) (*cloudflarehub.Console, cloudflarehub.ZoneRef, []cloudflarehub.DNSRecord, bool) {
	none := cloudflarehub.ZoneRef{}
	zone, found, err := rt.cloudflareZoneFor(r, host)
	if err != nil {
		rt.internalError(w, "api: detach domain: cloudflare visibility", err)
		return nil, none, nil, false
	}
	if !found {
		resp.Steps = append(resp.Steps, domainAttachStep{ID: "dns_record", Status: "skipped", Detail: "the zone is not in a connected Cloudflare account"})
		return nil, none, nil, true
	}
	if !rt.requireCloudflareGrant(w, r, store.CloudflareActionDNSWrite, store.CloudflareScope{Zone: zone.ID, Area: "dns"}) {
		return nil, none, nil, false
	}
	c, ok := rt.cloudflareConsoleFor(w, r, cloudflarehub.FeatureDNS, host)
	if !ok {
		return nil, none, nil, false
	}
	existing, err := c.ListDNSRecords(r.Context(), zone.ID)
	if err != nil {
		rt.cloudflareConsoleError(w, "api: detach domain: list dns", err)
		return nil, none, nil, false
	}
	del, unmanaged := detachPlan(existing, host, force)
	if len(del) == 0 && unmanaged > 0 {
		writeCloudflareDNSConflict(w, "dns_not_managed", cloudflarehub.ErrNotManaged.Error())
		return nil, none, nil, false
	}
	if force && slices.ContainsFunc(del, func(d cloudflarehub.DNSRecord) bool { return d.ManagedBy == nil }) && !dry {
		if !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, cloudflareDNSForceReason) {
			return nil, none, nil, false
		}
	}
	resp.DNS = &domainDetachDNS{Planned: append([]cloudflarehub.DNSRecord{}, del...), Removed: []cloudflarehub.DNSRecord{}}
	if dry {
		resp.Steps = append(resp.Steps, domainAttachStep{ID: "dns_record", Status: "planned"})
	}
	return c, cloudflarehub.ZoneRef{ID: zone.ID, Name: zone.Name}, del, true
}
