package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agentaddr"
	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/dnsleftover"
	"github.com/glincker/levelrail/internal/dnszones"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func leftoverAddress(context.Context) []string { return []string{"203.0.113.1"} }

func leftoverProvider() *fakeZoneProvider {
	p := newFakeZoneProvider()
	p.sets["z1"] = []dnszones.RecordSet{
		{Name: "old", Type: "A", TTL: 300, Values: []string{"203.0.113.1"}},
		{Name: "moved", Type: "A", TTL: 300, Values: []string{"203.0.113.1"}},
		{Name: "parked", Type: "A", TTL: 300, Values: []string{"203.0.113.1"}},
	}
	return p
}

func TestDNSLeftovers_DetectAndDelete(t *testing.T) {
	t.Parallel()
	p := leftoverProvider()
	rt, db, cookie := newDNSZoneTestRouter(t, p)
	rt.detectPublicIPs = leftoverAddress
	// A redirect needs a domain that owns it.
	if err := db.CreateStandaloneDomain(t.Context(), store.StandaloneDomain{Domain: "parked.example.com", Target: "127.0.0.1:3000", TargetKind: "port"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDomainRedirect(t.Context(), "parked.example.com", "https://example.org", 301); err != nil {
		t.Fatal(err)
	}

	rec := serveDNS(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/dns/zones/example.com/leftovers", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
	var got dnsLeftoversResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	groups := map[string]string{}
	for _, r := range got.Records {
		groups[r.Name] = r.Group
	}
	if groups["old"] != dnsleftover.GroupUnserved || groups["parked"] != dnsleftover.GroupInUse {
		t.Fatalf("groups = %v", groups)
	}

	// "moved" was seen with another value and "parked" is in use: both must stay.
	body := `{"records":[{"name":"old","type":"A","values":["203.0.113.1"]},{"name":"moved","type":"A","values":["203.0.113.9"]},{"name":"parked","type":"A","values":["203.0.113.1"]}]}`
	rec = serveDNS(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/dns/zones/example.com/leftovers/delete", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
	var del dnsLeftoverDeleteResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &del); err != nil {
		t.Fatal(err)
	}
	var results []string
	for _, r := range del.Results {
		results = append(results, r.Result)
	}
	if !slices.Equal(results, []string{leftoverDeleted, leftoverChanged, leftoverNowInUse}) {
		t.Fatalf("results = %v", results)
	}
	left, _ := p.ListRecordSets(t.Context(), p.zones[0])
	if len(left) != 2 {
		t.Fatalf("left = %+v", left)
	}
}

func leftoverGroups(t *testing.T, rt *Router, cookie *http.Cookie) map[string]string {
	t.Helper()
	rec := serveDNS(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/dns/zones/example.com/leftovers", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
	var got dnsLeftoversResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range got.Records {
		out[r.Name] = r.Group
	}
	return out
}

func TestDNSLeftovers_PlatformHostSettingsStayInUse(t *testing.T) {
	t.Parallel()
	p := leftoverProvider()
	rt, db, cookie := newDNSZoneTestRouter(t, p)
	rt.detectPublicIPs = leftoverAddress
	rt.doctorAgentAdvertiseHost = "old.example.com"
	if err := db.SetFixitSetting(t.Context(), agentaddr.SettingHost, "moved.example.com", "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	s, err := db.GetIngressSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.DNSCNAMETarget = "parked.example.com"
	if err := db.UpdateIngressSettings(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	for name, group := range leftoverGroups(t, rt, cookie) {
		if group != dnsleftover.GroupInUse {
			t.Errorf("%s: group %s, want in use", name, group)
		}
	}
}

func TestDNSLeftovers_DownloadMirrorHostStaysInUse(t *testing.T) {
	t.Parallel()
	rt, db, cookie := newDNSZoneTestRouter(t, leftoverProvider())
	rt.detectPublicIPs = leftoverAddress
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	if _, err := rt.runtimeSettings.Set(t.Context(), runtimesettings.KeyDownloadsMirrorURL, json.RawMessage(`"https://old.example.com/generic"`), "test"); err != nil {
		t.Fatal(err)
	}
	if groups := leftoverGroups(t, rt, cookie); groups["old"] != dnsleftover.GroupInUse {
		t.Fatalf("groups = %v", groups)
	}
}

// failingZoneProvider cannot read the records of one zone.
type failingZoneProvider struct{ *fakeZoneProvider }

func (f failingZoneProvider) ListRecordSets(ctx context.Context, z dnszones.Zone) ([]dnszones.RecordSet, error) {
	if z.ID == "secret" {
		return nil, errors.New("denied")
	}
	return f.fakeZoneProvider.ListRecordSets(ctx, z)
}

func TestDNSLeftovers_UnreadableZoneStopsWithoutNamingIt(t *testing.T) {
	t.Parallel()
	p := leftoverProvider()
	p.zones = append(p.zones, dnszones.Zone{ID: "secret", Name: "hidden.example", Provider: "cloudflare"})
	rt, _, cookie := newDNSZoneTestRouter(t, p)
	rt.dnsZoneProviders = func(context.Context) (map[string]dnszones.Provider, error) {
		return map[string]dnszones.Provider{p.name: failingZoneProvider{p}}, nil
	}
	rec := serveDNS(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/dns/zones/example.com/leftovers", ""))
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "hidden.example") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
}

func TestDNSLeftovers_ReplacedAgentAndRelayHostsStayInUse(t *testing.T) {
	t.Parallel()
	p := leftoverProvider()
	rt, db, cookie := newDNSZoneTestRouter(t, p)
	rt.detectPublicIPs = leftoverAddress
	if err := agentaddr.Add(t.Context(), db, "old.example.com", "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertEmailProvider(t.Context(), store.EmailProvider{ID: "p1", Role: store.EmailRolePrimary, Name: "relay", Enabled: true, Backend: store.EmailBackendSMTP, SMTPHost: "moved.example.com", SMTPPort: 25}); err != nil {
		t.Fatal(err)
	}
	groups := leftoverGroups(t, rt, cookie)
	if groups["old"] != dnsleftover.GroupInUse || groups["moved"] != dnsleftover.GroupInUse {
		t.Fatalf("groups = %v", groups)
	}
}

type brokenAccountHub struct {
	CloudflareHubService
	cloudflareAccountHub
	accounts []cloudflarehub.ZoneAccount
	stored   []cloudflarehub.Account
	err      error
}

func (h brokenAccountHub) AccountsWith(context.Context, string) ([]cloudflarehub.ZoneAccount, error) {
	return h.accounts, h.err
}

func (h brokenAccountHub) Accounts(context.Context) ([]cloudflarehub.Account, error) {
	return h.stored, nil
}

func TestLeftoverAccounts(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRouter(t)
	rt.cloudflareHub = brokenAccountHub{err: errors.New("unreadable")}
	if _, known, err := rt.leftoverAccounts(t.Context()); err == nil || known {
		t.Fatalf("unreadable account: known %v err %v", known, err)
	}
	rt.cloudflareHub = brokenAccountHub{stored: []cloudflarehub.Account{{ID: "expired"}}}
	if _, known, err := rt.leftoverAccounts(t.Context()); err != nil || known {
		t.Fatalf("expired account: known %v err %v", known, err)
	}
	rt.cloudflareHub = brokenAccountHub{accounts: []cloudflarehub.ZoneAccount{{ID: "added", Token: "x"}}}
	member := withCloudflareCaller(t.Context(), func() bool { return false })
	if _, known, err := rt.leftoverAccounts(member); err != nil || known {
		t.Fatalf("closed account: known %v err %v", known, err)
	}
}

// countingZoneProvider counts record reads.
type countingZoneProvider struct {
	*fakeZoneProvider
	reads *atomic.Int32
}

func (c countingZoneProvider) ListRecordSets(ctx context.Context, z dnszones.Zone) ([]dnszones.RecordSet, error) {
	if z.ID == "other" {
		c.reads.Add(1)
	}
	return c.fakeZoneProvider.ListRecordSets(ctx, z)
}

func TestDNSLeftovers_CacheIsForReadingOnly(t *testing.T) {
	t.Parallel()
	p := leftoverProvider()
	p.zones = append(p.zones, dnszones.Zone{ID: "other", Name: "example.org", Provider: "cloudflare"})
	rt, _, cookie := newDNSZoneTestRouter(t, p)
	var reads atomic.Int32
	rt.dnsZoneProviders = func(context.Context) (map[string]dnszones.Provider, error) {
		return map[string]dnszones.Provider{p.name: countingZoneProvider{p, &reads}}, nil
	}
	rt.detectPublicIPs = leftoverAddress
	leftoverGroups(t, rt, cookie)
	leftoverGroups(t, rt, cookie)
	if reads.Load() != 1 {
		t.Fatalf("reads after two checks = %d, want 1", reads.Load())
	}
	// A record in another zone now points at "old": the delete must see it.
	p.sets["other"] = []dnszones.RecordSet{{Name: "www", Type: "CNAME", Values: []string{"old.example.com."}}}
	body := `{"records":[{"name":"old","type":"A","values":["203.0.113.1"]}]}`
	rec := serveDNS(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/dns/zones/example.com/leftovers/delete", body))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), leftoverNowInUse) {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
}

// A new setting that looks like a host name must be placed here, so someone
// decides whether the value the check reads is the host or needs another source.
func TestLeftoverSources_CoverEveryHostSetting(t *testing.T) {
	t.Parallel()
	covered := map[string]string{
		"APP_PUBLIC_HOST": "dashboard", "APP_AGENT_ADVERTISE_HOST": "agent address", "agent_advertise_host": "agent address",
		"APP_DASHBOARD_URL": "environment", "APP_OIDC_ISSUER_URL": "environment", "APP_SMTP_HOST": "environment",
		"APP_ACME_DIRECTORY_URL": "environment", "ingress primary domain and CNAME target": "dashboard",
		"registry, status page and model hosts": "platform hosts", "SMTP, vault, sign-in and dashboard link": "settings",
		"backup endpoints": "backup storage",
	}
	for _, env := range leftoverEnvHosts {
		if covered[env] == "" {
			t.Errorf("environment %s has no entry", env)
		}
	}
	known := []string{
		"addons.index_url", "updates.announcements_feed_url", "audit.anchor_webhook_url", "ct_watch.source_url",
		"ingress.unmatched_redirect_url", "domainconnect.signer_url", "providers.hostinger.api_base_url", "ingress.lan_domain",
		"ingress.lan_address", "previews.domain", "doctor.reachability_dialback_url", "alerting.self_heartbeat_url",
		"updates.fallback_release_base_url", "ups.host", "mqtt.host", "git.submodules_credential_hosts", "git.lfs_hosts",
		"projects.clone_placeholder_domain", "cloud.engine_deny_addresses", "downloads.mirror_url", "telemetry.install_ping_url",
	}
	hostLike := regexp.MustCompile(`(host|hosts|url|domain|address|addresses|endpoint|origin|alias)$`)
	for _, d := range runtimesettings.Definitions() {
		text := d.Kind == runtimesettings.KindString || d.Kind == runtimesettings.KindStringList
		if text && hostLike.MatchString(d.Key) && !slices.Contains(known, d.Key) {
			t.Errorf("setting %s: check leftoverSources reads its host, then list it here", d.Key)
		}
	}
}

// Every table that names domains is either read by leftoverSources or holds only
// settings for a host one of them already lists. A new table must be placed here.
func TestLeftoverSources_CoverEveryDomainTable(t *testing.T) {
	t.Parallel()
	source := []string{"service_domains", "service_environment_domains", "static_site_domains", "domain_redirect", "parked_domains", "standalone_domains", "mail_domains"}
	settingsOnly := []string{
		"released_domains", "domain_limits", "domain_basic_auth", "domain_traffic_policies", "domain_moves", "domain_move_values",
		"domain_maintenance", "domain_waf", "domain_error_page", "domain_search_visibility", "domain_tls_cert", "domain_acme_challenge",
		"domain_auth_gate", "domain_client_certs", "domain_tuning", "domain_automation_runs", "domain_conditions_state", "domain_reach", "theauth_sso_domains",
		"domain_key_gates", "domain_api_keys", "domain_api_key_usage",
	}
	files, err := filepath.Glob("../store/migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("migrations not found: %v", err)
	}
	create := regexp.MustCompile(`(?i)CREATE TABLE (?:IF NOT EXISTS )?(\w*domain\w*)`)
	for _, f := range files {
		b, err := os.ReadFile(f) //nolint:gosec // repository files
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range create.FindAllStringSubmatch(string(b), -1) {
			name := strings.TrimSuffix(m[1], "_new")
			if !slices.Contains(source, name) && !slices.Contains(settingsOnly, name) {
				t.Errorf("table %s: add it to leftoverSources if it names a served host, else list it here", name)
			}
		}
	}
}

func TestDNSLeftovers_DeleteRefusesAgentToken(t *testing.T) {
	t.Parallel()
	p := leftoverProvider()
	rt, db, _ := newDNSZoneTestRouter(t, p)
	rt.detectPublicIPs = leftoverAddress
	token := "leftover-agent-token"
	if err := db.SaveAPIToken(t.Context(), store.APIToken{ID: "agent", Name: "agent", AgentName: "bot", TokenHash: hashToken(token), Abilities: []string{AbilityRoot}}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/example.com/leftovers/delete", strings.NewReader(`{"records":[{"name":"old","type":"A","values":["203.0.113.1"]}]}`))
	req.Header.Set("Authorization", "Bearer "+token)
	if rec := serveDNS(t, rt, req); rec.Code != http.StatusForbidden {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
	if left, _ := p.ListRecordSets(t.Context(), p.zones[0]); len(left) != 3 {
		t.Fatalf("left = %+v", left)
	}
}

func TestZoneUnderBase(t *testing.T) {
	t.Parallel()
	if !zoneUnderBase("example.com", []string{"*.example.com"}) || !zoneUnderBase("a.example.com", []string{"example.com"}) || zoneUnderBase("example.com", []string{"apps.example.com", ""}) {
		t.Fatal("zoneUnderBase")
	}
}

func TestDNSLeftovers_ReleasedServerAddress(t *testing.T) {
	t.Parallel()
	p := newFakeZoneProvider()
	p.sets["z1"] = []dnszones.RecordSet{
		{Name: "gone", Type: "A", TTL: 300, Values: []string{"198.51.100.9"}},
		{Name: "reused", Type: "A", TTL: 300, Values: []string{"198.51.100.10"}},
	}
	rt, db, cookie := newDNSZoneTestRouter(t, p)
	rt.detectPublicIPs = leftoverAddress
	for _, row := range []struct{ id, status, ip string }{
		{"a", store.NodeProvisionStatusDestroyed, "198.51.100.9"},
		{"b", store.NodeProvisionStatusDestroyed, "198.51.100.10"},
		{"c", store.NodeProvisionStatusReady, "198.51.100.10"},
	} {
		if err := db.SaveNodeProvision(t.Context(), store.NodeProvision{ID: row.id, Name: row.id, Status: row.status, IPAddress: row.ip, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	got := leftoverGroups(t, rt, cookie)
	if got["gone"] != dnsleftover.GroupUnserved || got["reused"] != dnsleftover.GroupElsewhere {
		t.Fatalf("groups = %v", got)
	}
}

type brokenNodeProvisions struct{ NodeProvisionStore }

func (brokenNodeProvisions) ListNodeProvisions(context.Context) ([]store.NodeProvision, error) {
	return nil, errors.New("unreadable")
}

func TestDNSLeftovers_UnreadableDeletedServersKeepTheRest(t *testing.T) {
	t.Parallel()
	p := newFakeZoneProvider()
	p.sets["z1"] = []dnszones.RecordSet{
		{Name: "old", Type: "A", TTL: 300, Values: []string{"203.0.113.1"}},
		{Name: "gone", Type: "A", TTL: 300, Values: []string{"198.51.100.9"}},
	}
	rt, db, cookie := newDNSZoneTestRouter(t, p)
	rt.detectPublicIPs = leftoverAddress
	rt.nodeProvisions = brokenNodeProvisions{db}
	got := leftoverGroups(t, rt, cookie)
	if got["old"] != dnsleftover.GroupUnserved || got["gone"] != dnsleftover.GroupElsewhere {
		t.Fatalf("groups = %v", got)
	}
}
