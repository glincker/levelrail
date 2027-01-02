// Package ingress implements the ingress controller: the
// reconcile.Controller that keeps Caddy's config (internal/ingress, ADR
// 005) in sync with every service that declares domains.
package ingress

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/canary"
	"github.com/glincker/levelrail/internal/dnszones"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/domainreach"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/loadbalancer"
	"github.com/glincker/levelrail/internal/meshpath"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/standalone"
	"github.com/glincker/levelrail/internal/staticroutes"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
	"github.com/glincker/levelrail/internal/tunnelpeer"
)

// ServiceStore is the narrow surface this controller needs from
// internal/store, so tests can fake it without a real database.
type ServiceStore interface {
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
	ListStaticSites(ctx context.Context) ([]store.StaticSite, error)
	GetIngressSettings(ctx context.Context) (store.IngressSettings, error)
	GetCloudflareDNSSettings(ctx context.Context) (store.CloudflareDNSSettings, error)
	// GetRoute53DNSSettings returns the Route53 DNS-01 platform-wide
	// row (migrations/0098), read fresh every Reconcile for the same
	// reason GetCloudflareDNSSettings is: a second, independent ACME
	// DNS-01 provider an operator can enable through PUT
	// /api/v1/settings/route53-dns (internal/api).
	GetRoute53DNSSettings(ctx context.Context) (store.Route53DNSSettings, error)
	GetGoogleCloudDNSSettings(ctx context.Context) (store.GoogleCloudDNSSettings, error)
	// ListDomainBasicAuth returns every domain currently protected by
	// HTTP Basic Auth (store.DomainBasicAuth, migrations/0052), read
	// fresh every Reconcile like everything else on this interface: an
	// operator setting or clearing a domain's basic auth through PUT/
	// DELETE /api/v1/apps/{name}/domains/{domain}/auth (internal/api)
	// must take effect on this controller's very next pass.
	ListDomainBasicAuth(ctx context.Context) ([]store.DomainBasicAuth, error)
	// ListDomainMaintenance returns every domain currently in
	// maintenance mode (migrations/0080), read fresh every Reconcile
	// for the same reason ListDomainBasicAuth is: an operator setting
	// or clearing maintenance mode through PUT/DELETE
	// /api/v1/apps/{name}/domains/{domain}/maintenance (internal/api)
	// must take effect on this controller's very next pass.
	ListDomainMaintenance(ctx context.Context) ([]string, error)
	// ListDomainTLSCerts returns every domain currently configured with a
	// BYO TLS certificate (migrations/0084), read fresh every Reconcile
	// for the same reason ListDomainBasicAuth is: an operator setting or
	// clearing a domain's certificate through PUT/DELETE
	// /api/v1/apps/{name}/domains/{domain}/tls-cert (internal/api) must
	// take effect on this controller's very next pass.
	ListDomainTLSCerts(ctx context.Context) ([]store.DomainTLSCert, error)
	// GetRegistrySettings returns the built-in registry's single
	// platform-wide row (store.RegistrySettings), read fresh every
	// Reconcile like GetIngressSettings: an operator enabling the
	// registry or changing its Host through PUT /api/v1/settings/registry
	// (internal/api) must take effect on this controller's very next
	// pass.
	GetRegistrySettings(ctx context.Context) (store.RegistrySettings, error)
	// ListDomainWAF returns every domain with opt-in WAF and/or rate
	// limiting configured (migrations/0091), read fresh every Reconcile
	// for the same reason ListDomainBasicAuth is: an operator setting or
	// clearing a domain's WAF/rate-limit config through PUT/DELETE
	// /api/v1/apps/{name}/domains/{domain}/waf (internal/api) must take
	// effect on this controller's very next pass. Unlike basic auth or
	// BYO TLS certs, there is no secret material here, so no resolver
	// option is needed to actually enforce it.
	ListDomainWAF(ctx context.Context) ([]store.DomainWAF, error)
	// ListDomainClientCerts returns every domain that requires a client
	// certificate, read fresh every pass.
	ListDomainClientCerts(ctx context.Context) ([]store.DomainClientCert, error)
	// ListDomainRedirects returns every domain currently configured to
	// redirect to a target URL (migrations/0102), read fresh every
	// Reconcile for the same reason ListDomainMaintenance is: an
	// operator setting or clearing a domain's redirect through PUT/
	// DELETE /api/v1/apps/{name}/domains/{domain}/redirect (internal/api)
	// must take effect on this controller's very next pass.
	ListDomainRedirects(ctx context.Context) ([]store.DomainRedirect, error)
	// ListAllDomainErrorPages returns every custom error page configured
	// across every domain (migrations/0105), read fresh every Reconcile
	// for the same reason ListDomainWAF is: an operator setting or
	// clearing a domain's error pages through PUT/DELETE
	// /api/v1/apps/{name}/domains/{domain}/error-pages (internal/api)
	// must take effect on this controller's very next pass.
	ListAllDomainErrorPages(ctx context.Context) ([]store.DomainErrorPage, error)
	// ListHiddenDomains returns domains that ask search engines to stay
	// away (migrations/0409), read fresh every pass.
	ListHiddenDomains(ctx context.Context) ([]string, error)
	// Batched application-controller readiness lookup, used by dialForService.
	GetConditionsForControllers(ctx context.Context, controllerNames []string) (map[string][]reconcile.Condition, error)
	// ListAllAppStreams returns every raw TCP stream
	// (migrations/0279_app_streams.sql) across every service, read
	// fresh every Reconcile like everything else on this interface: an
	// operator adding or removing a stream through POST/DELETE
	// /api/v1/apps/{name}/streams (internal/api) must take effect on
	// this controller's very next pass.
	ListAllAppStreams(ctx context.Context) ([]store.AppStream, error)
	// GetStatusPageSettings returns the status page's single settings
	// row, read fresh every Reconcile like GetRegistrySettings.
	GetStatusPageSettings(ctx context.Context) (store.StatusPageSettings, error)
}

// Applier is the narrow surface this controller needs from
// internal/ingress.Driver, so tests can fake it without starting a real
// Caddy instance. *ingress.Driver satisfies this.
type Applier interface {
	Apply(ctx context.Context, cfg *ingress.Config) error
}

// CloudflareDNSTokenResolver is the narrow surface this controller needs
// from internal/secrets.Manager to resolve the Cloudflare DNS-01 API
// token, mirroring cloudflaretunnel.TokenResolver's exact shape.
// *secrets.Manager satisfies this structurally.
type CloudflareDNSTokenResolver interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// Route53DNSCredentialResolver is the narrow surface this controller
// needs from internal/secrets.Manager to resolve the Route53 DNS-01
// access key pair, structurally identical to CloudflareDNSTokenResolver
// but named separately since the two resolve unrelated credentials
// under different serviceName namespaces. *secrets.Manager satisfies
// this structurally.
type Route53DNSCredentialResolver interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// GoogleCloudDNSKeyResolver resolves the Cloud DNS service account JSON.
// *secrets.Manager satisfies it structurally.
type GoogleCloudDNSKeyResolver interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// DNSTokenResolver resolves the DigitalOcean, Hetzner or Azure DNS credential.
// *secrets.Manager satisfies it structurally.
type DNSTokenResolver interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// DomainBasicAuthPasswordResolver is the narrow surface this controller
// needs from internal/secrets.Manager to resolve a domain's basic-auth
// password, structurally identical to CloudflareDNSTokenResolver but
// named separately since the two resolve unrelated credentials under
// different serviceName namespaces.
type DomainBasicAuthPasswordResolver interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// DomainTLSCertPEMResolver is the narrow surface this controller needs
// from internal/secrets.Manager to resolve a domain's BYO certificate
// and private key PEM text, structurally identical to
// DomainBasicAuthPasswordResolver but named separately since the two
// resolve unrelated material under different serviceName namespaces.
type DomainTLSCertPEMResolver interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

const (
	defaultServerName = "levelrail-ingress"
	defaultListenAddr = ":443"

	// defaultHTTPListenAddr is the port-80 equivalent WithHTTPListenAddr
	// overrides. Not itself bound as a listener (see
	// Server.AutomaticHTTPS's DisableRedir comment); only used to derive
	// HTTPPort for ingress.RoutesOptions, so an operator running two
	// instances on one host can still keep their real ACME HTTP-01
	// challenge off port 80 on the second one.
	defaultHTTPListenAddr = ":80"

	// defaultAdminListen keeps Caddy's unauthenticated admin API off unless the
	// caller names an address: any local process could replace the config over TCP.
	defaultAdminListen = ingress.AdminOff

	// dashboardRouteOwner is the pseudo-owner name the platform primary
	// domain's route claims in claimedHosts (firstDuplicateHost's
	// "name" parameter), so a conflict with an app or static site domain
	// logs something more useful than an empty string. Not a real
	// service or static site name and never looked up against either
	// table.
	dashboardRouteOwner = "platform dashboard"

	// registryRouteOwner is dashboardRouteOwner's exact counterpart for
	// the built-in registry's route.
	registryRouteOwner = "builtin registry"

	// statusPageRouteOwner: same process as the dashboard, shares its dial.
	statusPageRouteOwner = "public status page"
)

// Controller converges Caddy's config to match every service in
// ServiceStore that declares Domains and currently has a running
// container. Desired state is read fresh from ServiceStore on every
// Reconcile, never cached.
type Controller struct {
	tunnelRoutes func(context.Context) []string

	hostNetworkGrant func(ctx context.Context) bool
	// domainLimitCeilings reads the current domain limit ceilings each pass; nil leaves stored values as saved.
	domainLimitCeilings func(ctx context.Context) (bodyBytes int64, timeoutSeconds int)
	// domainTuningBounds reads the current tuning bounds each pass; nil leaves stored values as saved.
	domainTuningBounds func(ctx context.Context) TuningBounds
	// pass keeps rejected tuning and applied abuse policies; it outlives this
	// Controller when WithPassMemory is set.
	pass     *PassMemory
	passOnce sync.Once
	store    ServiceStore
	runtime  docker.Runtime
	driver   Applier
	logger   *slog.Logger

	// remoteDials keeps each app's last backend, so a container engine outage keeps routes;
	// it outlives this Controller when WithRemoteDials is set.
	remoteDials *RemoteDials

	// listing shares one local container listing across a single Reconcile.
	listing atomic.Pointer[containerListing]
	// inspected holds the local service containers read in one call at the start of a Reconcile.
	inspected atomic.Pointer[docker.InspectSet]
	// attempts memoizes each service's deploy attempts for a single Reconcile.
	attempts atomic.Pointer[attemptMemo]

	serverName     string
	requestStats   bool
	firewall       bool
	listenAddr     string
	httpListenAddr string
	httpRedirect   bool
	// fallbackCertLifetime feeds ingress.RoutesOptions.FallbackCertLifetime.
	fallbackCertLifetime time.Duration
	adminListen          string
	storageDir           string

	hardening    *ingress.Hardening
	inherited    *ingress.InheritedSockets
	holds        *ingress.HoldTracker
	deployHolds  *ingress.DeployHolds
	deployHoldOn func(context.Context) bool
	// previewNoindex is read every pass; nil means off.
	previewNoindex func(context.Context) bool
	// holdReasonGate reports whether hold pages may reveal the host's state.
	holdReasonGate func(context.Context) bool

	modelHosts ModelHostSource // nil is valid: no model routes, see WithModelHosts

	// dashboardDial is the control plane's own dashboard bind address
	// (see WithDashboardDial), reverse-proxied to whenever
	// store.IngressSettings.PrimaryDomain is set. Empty means "no
	// dashboard route", the default, matching how every currently
	// existing deployment has no such route today.
	dashboardDial string

	// standaloneControlPorts are this server's own listeners; standaloneDNS
	// overrides the resolver for standalone name targets (tests only).
	standaloneControlPorts []standalone.ControlPort
	standaloneDNS          trafficpolicy.Resolver
	// nextGraces lists a service's Next.js graced releases; nil disables skew routing.
	nextGraces func(service string, now time.Time) []store.NextAssetGrace

	// gateSecret authenticates built-in auth gate subrequests to the
	// dashboard's check endpoint; empty leaves built-in gated hosts unrouted.
	gateSecret string

	routeCheck *ingress.RouteCheck

	// registryDial is the built-in registry container's loopback dial
	// address (see WithRegistryDial), reverse-proxied to whenever
	// store.RegistrySettings.Enabled and .Host are both set. Empty means
	// "no registry route", the default, the same shape dashboardDial's
	// own absence already has.
	registryDial string

	// certStore, if set via WithCertStore, is built into a
	// *ingress.SQLiteStorage and registered with ingress.SetActiveCertStorage
	// once, in New, rather than on every Reconcile. certStorage is the
	// resulting ingress.RoutesOptions.CertStorage value; nil means
	// "storageDir/file storage instead" (see WithCertStore).
	certStore   ingress.CertStore
	certStorage any
	servedHosts ServedHostsRecorder
	domainConds DomainConditionsRecorder
	// dns01Hosts lists hosts that use DNS-01 on their own, read every pass.
	dns01Hosts DNS01HostLister
	issues     domainIssues

	// auditRecorder, if set via WithAuditRecorder, is attached to the
	// same SQLiteStorage certStore builds, so a certificate issuance or
	// renewal that storage detects gets a system-actor audit_log row
	// (see ingress.SQLiteStorage.Store). Nil means no such row is ever
	// written, unchanged from this controller's behavior before this
	// field existed.
	auditRecorder ingress.AuditRecorder

	// dnsTokens, if set via WithCloudflareDNSTokens, is resolved fresh
	// every Reconcile pass whenever store.CloudflareDNSSettings.Enabled
	// is true, and threaded through to
	// ingress.RoutesOptions.CloudflareDNSAPIToken. Nil (the default)
	// means no wildcard domain ever gets Cloudflare DNS-01, unchanged
	// from this controller's behavior before this field existed.
	dnsTokens CloudflareDNSTokenResolver
	// hubDNSToken is read every pass, only when no other DNS-01 provider is enabled; nil means off.
	hubDNSToken func(context.Context) (string, error)
	// hubDNSTokenFor names the token of the account that holds host's zone; nil means hubDNSToken serves every zone.
	hubDNSTokenFor func(ctx context.Context, host string) (string, error)
	// behindNAT and dnsZone let detection pick DNS-01; see WithAutoDNS01.
	behindNAT func(context.Context) bool
	dnsZone   func(ctx context.Context, provider, host string) domainreach.Zone
	// delegationLimits is read on use; nil means the built-in limits.
	delegationLimits func(context.Context) DelegationLimits
	// dns01AllHosts is read every pass so the stored setting applies without a restart; nil means off.
	dns01AllHosts func(context.Context) bool
	// stableSleepRoutes is read every pass; nil means off.
	stableSleepRoutes func(context.Context) bool
	// previewWildcard is read every pass so previews.domain changes apply without a restart; nil means off.
	previewWildcard func(context.Context) PreviewWildcardState
	// previewGateRequired names the preview services that must not be routed before their gate row exists.
	previewGateRequired func(context.Context) ([]string, error)
	// previewFallbackGates maps a gated preview's fallback host to its app, rebuilt every pass.
	previewFallbackGates map[string]string
	// lanDomain is read every pass; nil or empty means off.
	lanDomain func(context.Context) string
	// fallbackCerts returns the ingress.fallback_certs mode; nil means eager.
	fallbackCerts    func(context.Context) string
	internalSuffixes func(context.Context) []string
	// issueWildcardDNS reports whether a fallback host may order its certificate at creation; nil means yes.
	issueWildcardDNS func(context.Context) bool

	// route53Creds, if set via WithRoute53DNSCredentials, is resolved
	// fresh every Reconcile pass whenever store.Route53DNSSettings.
	// Enabled is true, the same shape dnsTokens has for Cloudflare's own
	// credential. Nil (the default) means no wildcard domain ever gets
	// Route53 DNS-01. With several providers enabled, each host uses the
	// one that holds its zone; see dnsProviderPicker.
	route53Creds Route53DNSCredentialResolver

	// gcdKeys, if set via WithGoogleCloudDNSKey, enables Cloud DNS DNS-01.
	// It ranks after Cloudflare and Route53 in resolveDNSProviders.
	gcdKeys GoogleCloudDNSKeyResolver

	// dnsTokens, if set via WithDNSTokens, enables DigitalOcean, Hetzner and Azure DNS-01 after Cloud DNS.
	tokenDNSCreds DNSTokenResolver

	// basicAuthSecrets, if set via WithDomainBasicAuthSecrets, is
	// resolved fresh every Reconcile pass for every domain returned by
	// ServiceStore.ListDomainBasicAuth. Nil (the default) means no
	// domain ever gets a basic_auth handler, unchanged from this
	// controller's behavior before this feature existed.
	basicAuthSecrets DomainBasicAuthPasswordResolver
	// basicAuthHashes keeps the config identical across passes while passwords are unchanged.
	basicAuthHashes basicAuthHashCache

	// tlsCertSecrets, if set via WithDomainTLSCertSecrets, is resolved
	// fresh every Reconcile pass for every domain returned by
	// ServiceStore.ListDomainTLSCerts. Nil (the default) means no domain
	// ever gets a BYO certificate loaded, unchanged from this
	// controller's behavior before this feature existed.
	tlsCertSecrets DomainTLSCertPEMResolver
	// tlsLibrarySettings reads the live own certificates library switches; nil uses the defaults.
	tlsLibrarySettings func(context.Context) TLSLibrarySettings

	// publicHost is APP_PUBLIC_HOST (see WithPublicHost): this control
	// plane's own advertised address, the same value internal/api's
	// domain-check feature already uses. When it's a real, publicly
	// routable IP literal, a service with no domains configured gets a
	// zero-config ingress.FallbackDomain route instead of no route at
	// all. Empty (the default) means no fallback ever gets synthesized,
	// unchanged from this controller's behavior before this feature
	// existed.
	publicHost string
	// publicHosts reads the live address each pass; nil keeps publicHost. See WithLivePublicHost.
	publicHosts func(context.Context) (live string, previous []string)
	// previousHosts are earlier addresses whose automatic hostnames stay routed.
	previousHosts []string

	lbSource      LoadBalancerSource // nil disables load balancing
	sleepSource   SleepSource        // nil disables wake routes for sleeping apps
	sleepGate     SleepGate
	wakeDial      string
	wakeToken     string
	canarySource  CanarySource // nil disables canary traffic splitting
	canaryDials   *canary.Dials
	implicitLB    bool // see WithImplicitLoadBalancing
	lbRegistry    *loadbalancer.Registry
	nodeUpstreams NodeUpstreamResolver
	meshPaths     meshpath.Resolver

	// tunnels routes mesh-less nodes through the agent session; tunnelTargets is this pass's set.
	tunnels       *AgentTunnels
	tunnelTargets []ingress.TunnelTarget

	// localNodeID is this control plane's own node ID (see WithLocalNodeID).
	localNodeID string

	// policyTargets caches checked forwarder addresses (controller_policies.go).
	policyTargets targetCache
}

// isLocalNode mirrors internal/api's Router.isLocalNode: "" is always local.
func (c *Controller) isLocalNode(nodeID string) bool {
	return nodeID == "" || nodeID == c.localNodeID
}

// Option configures optional Controller behavior.
type Option func(*Controller)

// WithHostNetworkGrant wires the live templates.cap_host_network setting; unset fails closed.
func WithHostNetworkGrant(on func(context.Context) bool) Option {
	return func(ctrl *Controller) { ctrl.hostNetworkGrant = on }
}

func (c *Controller) hostNetworkOn(ctx context.Context) bool {
	return c.hostNetworkGrant != nil && c.hostNetworkGrant(ctx)
}

// WithFirewall puts the instance firewall in front of every route.
func WithFirewall() Option {
	return func(ctrl *Controller) { ctrl.firewall = true }
}

// WithRequestStats makes every proxied route count requests for the
// per-app request metrics.
func WithRequestStats() Option {
	return func(ctrl *Controller) { ctrl.requestStats = true }
}

// WithHardening applies edge limits, failover defaults and the friendly 503
// page to every proxied route.
func WithHardening(h ingress.Hardening) Option {
	return func(c *Controller) { c.hardening = &h }
}

// WithInheritedSockets serves ingress from systemd passed listeners.
func WithInheritedSockets(s *ingress.InheritedSockets) Option {
	return func(c *Controller) { c.inherited = s }
}

// WithHoldReasonGate lets the hold page state why a host is down, only while
// the gate reports true (ingress.diagnostic_show_state); unset keeps it generic.
func WithHoldReasonGate(g func(context.Context) bool) Option {
	return func(c *Controller) { c.holdReasonGate = g }
}

// WithHoldTracker keeps a host answering a friendly 503 for the tracker's
// window after its backend disappears. The tracker must outlive this controller.
func WithHoldTracker(t *ingress.HoldTracker) Option {
	return func(c *Controller) { c.holds = t }
}

// WithServerName overrides the name Caddy's config keys the shared server
// under (apps.http.servers.<name>). Defaults to "levelrail-ingress".
// Arbitrary, used only for logging/introspection.
func WithServerName(name string) Option {
	return func(c *Controller) { c.serverName = name }
}

// WithListenAddr overrides the Caddy network address the shared HTTPS
// listener binds. Defaults to ":443".
func WithListenAddr(addr string) Option {
	return func(c *Controller) { c.listenAddr = addr }
}

// WithFallbackCertLifetime sets how long the locally signed certificate that
// stands in for a failed public issuance lives before ACME is retried.
func WithFallbackCertLifetime(d time.Duration) Option {
	return func(c *Controller) { c.fallbackCertLifetime = d }
}

// WithHTTPRedirect makes Caddy serve the HTTP port and redirect every
// routed host to https, instead of leaving the port closed.
func WithHTTPRedirect(on bool) Option {
	return func(c *Controller) { c.httpRedirect = on }
}

// WithHTTPListenAddr overrides this instance's HTTP/port-80 equivalent,
// used to derive ingress.RoutesOptions.HTTPPort (see that field's own
// doc comment). Defaults to ":80". This package never binds addr itself
// as a listener; only its port number is used, so a host or scheme
// prefix, if given, is ignored.
func WithHTTPListenAddr(addr string) Option {
	return func(c *Controller) { c.httpListenAddr = addr }
}

// WithAdminListen sets Caddy's admin API bind address. It is off by default,
// see defaultAdminListen.
func WithAdminListen(addr string) Option {
	return func(c *Controller) { c.adminListen = addr }
}

// WithStorageDir overrides Caddy's certificate/ACME-account storage root
// (internal/ingress.FileStorage). Empty (the default) keeps Caddy's own
// OS-specific default location. Production wiring (not
// yet built) should point this at a path under the control plane's data
// directory once that constant exists; this package does not invent one,
// keeping with the repo's brand/path indirection rule (no hardcoded
// paths outside the shared data-directory constant).
func WithStorageDir(dir string) Option {
	return func(c *Controller) { c.storageDir = dir }
}

// WithCertStore points Caddy's certificate/ACME-account storage at
// internal/store's SQLite instead of the local
// filesystem, so multi-node deployments share cert state instead of each
// node maintaining its own certificate storage. Takes precedence over
// WithStorageDir if both are set. certStore is typically
// the same *store.DB already passed to New as the ServiceStore; New
// builds it into an ingress.SQLiteStorage and registers it via
// ingress.SetActiveCertStorage exactly once, not on every Reconcile.
func WithCertStore(certStore ingress.CertStore) Option {
	return func(c *Controller) { c.certStore = certStore }
}

// ServedHostsRecorder persists the hostnames an applied config serves.
type ServedHostsRecorder interface {
	ReplaceServedHosts(ctx context.Context, hosts []string) error
}

// WithServedHostsRecorder records every hostname the applied config serves,
// the evidence the orphan reaper needs before it may drop a certificate.
func WithServedHostsRecorder(r ServedHostsRecorder) Option {
	return func(c *Controller) { c.servedHosts = r }
}

// DomainConditionsRecorder persists each pass's per-domain problems.
type DomainConditionsRecorder interface {
	ReplaceDomainConditions(ctx context.Context, conds []store.DomainCondition) error
}

// WithDomainConditionsRecorder records dropped and downgraded domains so the
// domain list can show why instead of the pass only logging a warning.
func WithDomainConditionsRecorder(r DomainConditionsRecorder) Option {
	return func(c *Controller) { c.domainConds = r }
}

// DNS01HostLister returns the hosts switched to DNS-01 one by one.
type DNS01HostLister interface {
	ListDNS01Domains(ctx context.Context) ([]string, error)
}

// WithDNS01HostLister lets single hosts use DNS-01 without the all-hosts switch.
func WithDNS01HostLister(l DNS01HostLister) Option {
	return func(c *Controller) { c.dns01Hosts = l }
}

// perHostDNS01 keeps only listed hosts this pass really serves, so a stale
// row for a removed domain changes nothing.
func (c *Controller) perHostDNS01(ctx context.Context, claimed map[string]string) []string {
	if c.dns01Hosts == nil {
		return nil
	}
	list, err := c.dns01Hosts.ListDNS01Domains(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: list per-host dns01 failed", slog.String("error", err.Error()))
		return nil
	}
	var out []string
	for _, h := range list {
		if _, ok := claimed[h]; ok {
			out = append(out, h)
		}
	}
	return out
}

// WithAuditRecorder records a system-actor audit_log row for every
// certificate issuance or renewal the SQLiteStorage built from
// WithCertStore detects (ingress.SQLiteStorage.Store), the only way a
// background Caddy-driven renewal, with no request behind it, ever shows
// up in GET /api/v1/audit-log. Has no effect unless WithCertStore is also
// set: there is no SQLiteStorage to attach it to otherwise. ar is
// typically the same *store.DB already passed as certStore.
func WithAuditRecorder(ar ingress.AuditRecorder) Option {
	return func(c *Controller) { c.auditRecorder = ar }
}

// WithDashboardDial enables routing the control plane's own dashboard
// through this controller's shared Caddy server whenever an operator
// sets a primary domain (store.IngressSettings.PrimaryDomain, PUT
// /api/v1/settings/ingress). dial is a host:port reverse-proxy target
// for the dashboard's own existing *http.Server (cmd/levelrail's
// httpAddr(), normalized to a loopback dial address the same way
// routeFor already normalizes a service container's published port: the
// dashboard's own bind address is often ":8080", listen-on-every-
// interface shorthand that isn't itself a valid dial target, so the
// caller is expected to pass the loopback-normalized form). Without this
// option (the default), a configured PrimaryDomain is silently not
// routed: this mirrors every other optional Controller capability in
// this file (WithCertStore, and so on) failing closed rather than
// erroring when its prerequisite wiring is absent.
func WithDashboardDial(dial string) Option {
	return func(c *Controller) { c.dashboardDial = dial }
}

// WithGateSecret sets the shared secret built-in auth gates present to the
// dashboard's gate check endpoint.
func WithGateSecret(secret string) Option {
	return func(c *Controller) { c.gateSecret = secret }
}

// WithRegistryDial enables routing the built-in container registry
// (internal/reconcile/registry) through this controller's shared Caddy
// server whenever an operator enables it with a Host set (PUT
// /api/v1/settings/registry). dial is the registry container's own
// loopback dial address (127.0.0.1 plus registry.HostPort), the same
// "published port, dialed via loopback" shape WithDashboardDial's own
// doc comment establishes. No basic_auth handler is added here: the
// registry container enforces its own htpasswd auth
// (internal/reconcile/registry's own doc comment), so this route is a
// plain TLS-terminating reverse proxy, the same shape the dashboard
// route already has. Without this option (the default), an enabled
// registry with a Host set is silently not routed, matching
// WithDashboardDial's own "fails closed" absence behavior.
func WithRegistryDial(dial string) Option {
	return func(c *Controller) { c.registryDial = dial }
}

// WithCloudflareDNSTokens enables Cloudflare DNS-01 for wildcard domains
// (see internal/ingress.IsWildcardDomain) by resolving the API token
// internal/secrets stores under store.CloudflareDNSSecretsKey(), whenever
// store.CloudflareDNSSettings.Enabled is true. Without this option (the
// default), wildcard hosts reconcile exactly as before this feature
// existed.
func WithCloudflareDNSTokens(resolver CloudflareDNSTokenResolver) Option {
	return func(c *Controller) { c.dnsTokens = resolver }
}

// WithHubDNSToken supplies the connected Cloudflare account's token when it may edit DNS, or "".
// It is used only while no other provider is enabled, and only for zones WithAutoDNS01's zone
// lookup says the account manages.
func WithHubDNSToken(fn func(context.Context) (string, error)) Option {
	return func(c *Controller) { c.hubDNSToken = fn }
}

// WithHubDNSTokenFor picks the connected account per host. An error or "" keeps the host off DNS-01.
func WithHubDNSTokenFor(fn func(ctx context.Context, host string) (string, error)) Option {
	return func(c *Controller) { c.hubDNSTokenFor = fn }
}

// WithDNS01AllHosts supplies the live DNS-01-for-every-host switch, resolved on each pass.
func WithDNS01AllHosts(fn func(context.Context) bool) Option {
	return func(c *Controller) { c.dns01AllHosts = fn }
}

// WithStableSleepRoutes supplies the live switch that keeps a sleeping app's routes in the config.
func WithStableSleepRoutes(fn func(context.Context) bool) Option {
	return func(c *Controller) { c.stableSleepRoutes = fn }
}

// PreviewWildcardState is the live preview domain and whether its wildcard DNS record is confirmed.
type PreviewWildcardState struct {
	Domain    string
	Confirmed bool
	Keep      []string
	// Hosts are the hosts of real preview deploys, the only ones the wildcard replaces.
	Hosts []string
}

// WithPreviewWildcard supplies the live preview domain state, resolved on each pass.
func WithPreviewWildcard(fn func(context.Context) PreviewWildcardState) Option {
	return func(c *Controller) { c.previewWildcard = fn }
}

// previewWildcardFor returns the wildcard subject to request, or an empty one after
// recording why none is requested. It never falls back silently.
func (c *Controller) previewWildcardFor(ctx context.Context, dnsGap func(host string) string) ingress.PreviewWildcard {
	if c.previewWildcard == nil {
		return ingress.PreviewWildcard{}
	}
	st := c.previewWildcard(ctx)
	if st.Domain == "" {
		return ingress.PreviewWildcard{}
	}
	host := "*." + st.Domain
	switch {
	case !st.Confirmed:
		c.issues.note(host, store.DomainCondDNS01Unavailable, store.DomainConditionDegraded,
			"the wildcard DNS record for the preview domain is not confirmed, so previews keep per-host certificates")
	case dnsGap(host) != "":
		c.issues.note(host, store.DomainCondDNS01Unavailable, store.DomainConditionDegraded,
			dnsGap(host)+": the preview wildcard certificate needs DNS-01, so previews keep per-host certificates")
	default:
		return ingress.PreviewWildcard{Domain: st.Domain, Keep: st.Keep, Hosts: st.Hosts}
	}
	return ingress.PreviewWildcard{}
}

// noteMissingDNS01 records, per domain, why DNS-01 is skipped with no usable provider.
func (c *Controller) noteMissingDNS01(ctx context.Context, claimed map[string]string, acmeOn bool) {
	allHosts := acmeOn && c.dns01AllHostsOn(ctx)
	for host := range claimed {
		switch {
		case acmeOn && ingress.IsWildcardDomain(host):
			c.issues.note(host, store.DomainCondDNS01Unavailable, store.DomainConditionDegraded,
				"wildcard certificate needs a DNS provider for DNS-01 and none is enabled, so only HTTP-01 is attempted and will fail for the wildcard")
		case allHosts:
			c.issues.note(host, store.DomainCondDNS01Unavailable, store.DomainConditionDegraded,
				"DNS-01 for all hosts is on but no DNS provider is usable, so it is skipped and HTTP-01 is used; connect a provider or turn the setting off")
		}
	}
	if allHosts {
		return
	}
	for _, host := range c.perHostDNS01(ctx, claimed) {
		c.issues.note(host, store.DomainCondDNS01Unavailable, store.DomainConditionDegraded,
			"this domain asked for a DNS-01 certificate but no DNS provider is enabled, so HTTP-01 is used")
	}
}

// noteUnmanagedDNS01 records, per domain that wants DNS-01, that the hub account cannot provide it.
func (c *Controller) noteUnmanagedDNS01(ctx context.Context, claimed map[string]string, acmeOn bool, allowed func(string) bool) {
	if !acmeOn {
		return
	}
	allHosts, perHost, suffixes := c.dns01AllHostsOn(ctx), c.perHostDNS01(ctx, claimed), c.internalSuffixesNow(ctx)
	for host := range claimed {
		wanted := allHosts || ingress.IsWildcardDomain(host) || slices.Contains(perHost, host)
		if wanted && ingress.ACMEIssuable(host, suffixes...) && !allowed(host) {
			c.issues.note(host, store.DomainCondDNS01Unavailable, store.DomainConditionDegraded,
				"the connected Cloudflare account does not manage this domain's zone, so HTTP-01 is used; connect the DNS provider that does")
		}
	}
}

// WithLANDomain supplies the live ingress.lan_domain value, resolved on each pass.
func WithLANDomain(fn func(context.Context) string) Option {
	return func(c *Controller) { c.lanDomain = fn }
}

// lanDomainFor returns the LAN domain, recording why no wildcard is requested when DNS-01 is not possible.
func (c *Controller) lanDomainFor(ctx context.Context, dnsGap func(host string) string) string {
	if c.lanDomain == nil {
		return ""
	}
	domain := c.lanDomain(ctx)
	if domain == "" {
		return ""
	}
	if gap := dnsGap("*." + domain); gap != "" {
		c.issues.note("*."+domain, store.DomainCondDNS01Unavailable, store.DomainConditionDegraded,
			gap+": names under the LAN domain need DNS-01 for a trusted certificate")
		return ""
	}
	return domain
}

// WithInternalSuffixes supplies the live ingress.internal_suffixes value, resolved on each pass.
func WithInternalSuffixes(fn func(context.Context) []string) Option {
	return func(c *Controller) { c.internalSuffixes = fn }
}

func (c *Controller) internalSuffixesNow(ctx context.Context) []string {
	if c.internalSuffixes == nil {
		return nil
	}
	return c.internalSuffixes(ctx)
}

// WithFallbackCerts supplies the live ingress.fallback_certs mode, resolved on each pass.
func WithFallbackCerts(fn func(context.Context) string) Option {
	return func(c *Controller) { c.fallbackCerts = fn }
}

// WithIssueForWildcardDNSHosts supplies the live ingress.issue_for_wildcard_dns_hosts value, resolved on each pass.
func WithIssueForWildcardDNSHosts(fn func(context.Context) bool) Option {
	return func(c *Controller) { c.issueWildcardDNS = fn }
}

func (c *Controller) lazyFallbackCerts(ctx context.Context) bool {
	if c.issueWildcardDNS != nil && !c.issueWildcardDNS(ctx) {
		return true
	}
	return c.fallbackCerts != nil && c.fallbackCerts(ctx) == "lazy"
}

func (c *Controller) dns01AllHostsOn(ctx context.Context) bool {
	return c.dns01AllHosts != nil && c.dns01AllHosts(ctx)
}

// DNSProviderConnected reports whether a DNS-01 provider is enabled with usable credentials,
// the same check a reconcile pass makes, so the API can refuse a setting the build would reject.
func DNSProviderConnected(ctx context.Context, svcStore ServiceStore, opts ...Option) bool {
	list, _ := New(svcStore, nil, nil, opts...).resolveDNSProviders(ctx)
	return len(list) > 0
}

// DNS01Covers reports whether a reconcile pass could order host's certificate over DNS-01.
func DNS01Covers(ctx context.Context, svcStore ServiceStore, host string, opts ...Option) bool {
	c := New(svcStore, nil, nil, opts...)
	list, fromHub := c.resolveDNSProviders(ctx)
	if len(list) == 0 || !fromHub {
		return len(list) > 0
	}
	return c.hubManages(ctx, host) && (c.hubDNSTokenFor == nil || c.hubProviderPicker(ctx)(host) != nil)
}

// WithRoute53DNSCredentials enables Route53 DNS-01 for wildcard domains
// by resolving the access key pair internal/secrets stores under
// store.Route53DNSSecretsKey(), whenever store.Route53DNSSettings.
// Enabled is true. Without this option (the default), Route53 is never
// used, unchanged from this controller's behavior before this feature
// existed. See dnsTokens/route53Creds's own doc comment for the
// precedence rule when both providers are enabled at once.
func WithRoute53DNSCredentials(resolver Route53DNSCredentialResolver) Option {
	return func(c *Controller) { c.route53Creds = resolver }
}

// WithGoogleCloudDNSKey enables Google Cloud DNS DNS-01 for wildcard
// domains whenever store.GoogleCloudDNSSettings.Enabled is true.
func WithGoogleCloudDNSKey(resolver GoogleCloudDNSKeyResolver) Option {
	return func(c *Controller) { c.gcdKeys = resolver }
}

// WithDNSTokens enables DigitalOcean, Hetzner and Azure DNS-01 for wildcard
// domains whenever the provider is enabled in store.
func WithDNSTokens(resolver DNSTokenResolver) Option {
	return func(c *Controller) { c.tokenDNSCreds = resolver }
}

// WithDomainBasicAuthSecrets enables HTTP Basic Auth on any domain
// present in store.DomainBasicAuth by resolving its password through
// internal/secrets.Manager under store.DomainBasicAuthSecretsKey(domain).
// Without this option (the default), domain_basic_auth rows exist in
// the store but are never enforced, the same "fails closed" shape
// WithCloudflareDNSTokens's own absence already has.
func WithDomainBasicAuthSecrets(resolver DomainBasicAuthPasswordResolver) Option {
	return func(c *Controller) { c.basicAuthSecrets = resolver }
}

// WithDomainTLSCertSecrets enables loading a BYO certificate for any
// domain present in store.DomainTLSCert by resolving its certificate and
// private key PEM through internal/secrets.Manager under
// store.DomainTLSCertSecretsKey(domain). Without this option (the
// default), domain_tls_cert rows exist in the store but are never
// loaded, the same "fails closed" shape WithDomainBasicAuthSecrets's own
// absence already has; unlike that case, failing to resolve a BYO
// certificate falls back to Caddy's normal automatic ACME/internal
// issuance for that host rather than leaving it unrouted, since an
// unloadable certificate is an availability problem, not a security
// control to fail closed on the way an unresolvable password is.
func WithDomainTLSCertSecrets(resolver DomainTLSCertPEMResolver) Option {
	return func(c *Controller) { c.tlsCertSecrets = resolver }
}

// WithLocalNodeID sets this control plane's own node ID, letting Reconcile
// tell a locally-placed service apart from one on an unreachable node.
func WithLocalNodeID(id string) Option {
	return func(c *Controller) { c.localNodeID = id }
}

// WithPublicHost sets APP_PUBLIC_HOST for the zero-config fallback
// domain feature (see the Controller.publicHost field's own doc
// comment and ingress.FallbackDomain). Passing a hostname instead of an
// IP literal, or leaving this unset, both mean "never synthesize a
// fallback," the same as today: FallbackDomain itself is what actually
// enforces the IP-literal, publicly-routable requirement.
func WithPublicHost(host string) Option {
	return func(c *Controller) { c.publicHost = host }
}

// WithLivePublicHost reads the server address at the start of every pass. An empty live
// answer keeps the last one; hostnames built from previous stay routed beside the live ones.
func WithLivePublicHost(fn func(context.Context) (live string, previous []string)) Option {
	return func(c *Controller) { c.publicHosts = fn }
}

func (c *Controller) refreshPublicHost(ctx context.Context) {
	if c.publicHosts == nil {
		return
	}
	if live, previous := c.publicHosts(ctx); live != "" {
		c.publicHost, c.previousHosts = live, previous
	}
}

func withAutoHost(live string, previous []string) []string {
	if live == "" {
		return previous
	}
	return append([]string{live}, previous...)
}

// autoHostnames derives the automatic hostnames of one pass.
type autoHostnames struct {
	live     ingress.FallbackResolver
	previous []ingress.FallbackResolver
	// configured maps every host someone chose to its owner; an automatic name never takes one.
	configured map[string]string
}

func (c *Controller) loadAutoHostnames(ctx context.Context, services []store.DesiredService, sites []store.StaticSite, envSets map[string]map[string][]string) autoHostnames {
	a := autoHostnames{live: ingress.LoadFallbackResolver(ctx, c.store, c.publicHost), configured: map[string]string{}}
	for _, h := range c.previousHosts {
		a.previous = append(a.previous, ingress.LoadFallbackResolver(ctx, c.store, h))
	}
	add := func(owner string, hosts ...string) {
		for _, h := range hosts {
			if h = strings.ToLower(h); a.configured[h] == "" {
				a.configured[h] = owner
			}
		}
	}
	for _, svc := range services {
		add(svc.Name, routedDomains(svc, envSets)...)
	}
	for _, site := range sites {
		add(site.Name, site.Domains...)
	}
	// A failed read here also fails standaloneRoutes, so the pass applies nothing.
	if src, ok := c.store.(StandaloneDomainStore); ok {
		if rows, err := src.ListStandaloneDomains(ctx); err == nil {
			for _, d := range rows {
				add(standaloneRouteOwner, d.Domain)
			}
		}
	}
	return a
}

// configuredElsewhere reports that someone chose host for anything but name.
func (a autoHostnames) configuredElsewhere(name, host string) bool {
	owner := a.configured[host]
	return owner != "" && owner != name
}

// hosts is name's live automatic hostname, "" when it has none, and its earlier ones no other owner uses.
func (a autoHostnames) hosts(name string, claimed map[string]string) (live string, previous []string) {
	if live, _ = a.live.Domain(name); a.configuredElsewhere(name, live) {
		live = ""
	}
	for _, r := range a.previous {
		h, ok := r.Domain(name)
		if !ok || h == live || a.configuredElsewhere(name, h) || slices.Contains(previous, h) {
			continue
		}
		if owner, taken := claimed[h]; taken && owner != name {
			continue
		}
		previous = append(previous, h)
	}
	return live, previous
}

// beside is the automatic hostnames name also answers on next to its own domains.
func (a autoHostnames) beside(name string, claimed map[string]string, configured []string) (live string, previous []string) {
	live, previous = a.hosts(name, claimed)
	taken := func(h string) bool {
		owner, ok := claimed[h]
		return (ok && owner != name) || slices.ContainsFunc(configured, func(c string) bool { return strings.EqualFold(c, h) })
	}
	if taken(live) {
		live = ""
	}
	return live, slices.DeleteFunc(previous, taken)
}

// capped lists the automatic hostnames a spend cap covers: earlier ones too, or an old URL would
// dodge it, but never a host the platform serves.
func (a autoHostnames) capped(name string, claimed map[string]string) []string {
	live, previous := a.hosts(name, claimed)
	return slices.DeleteFunc(withAutoHost(live, previous), func(h string) bool {
		owner, taken := claimed[h]
		return taken && owner != name
	})
}

// routable is hosts without the names a required preview password does not cover yet.
func (a autoHostnames) routable(name string, claimed map[string]string, needsGate bool, auth map[string]store.DomainBasicAuth) (live string, previous []string) {
	live, previous = a.hosts(name, claimed)
	if !needsGate {
		return live, previous
	}
	if _, gated := auth[live]; !gated {
		live = ""
	}
	return live, gatedHostsOnly(previous, auth)
}

// WithLogger overrides the logger used for per-service skip decisions.
// Defaults to slog.Default().
func WithLogger(logger *slog.Logger) Option {
	return func(c *Controller) { c.logger = logger }
}

// New builds a Controller.
func New(svcStore ServiceStore, runtime docker.Runtime, driver Applier, opts ...Option) *Controller {
	c := &Controller{
		store:          svcStore,
		runtime:        runtime,
		driver:         driver,
		logger:         slog.Default(),
		serverName:     defaultServerName,
		listenAddr:     defaultListenAddr,
		httpListenAddr: defaultHTTPListenAddr,
		adminListen:    defaultAdminListen,
		lbRegistry:     loadbalancer.NewRegistry(),
		remoteDials:    NewRemoteDials(nil),
		pass:           NewPassMemory(),
	}
	for _, opt := range opts {
		opt(c)
	}
	if c.certStore != nil {
		// Built after every Option has run, not inside WithCertStore
		// itself, so the SQLiteStorage's logger reflects a later
		// WithLogger call regardless of Option ordering.
		storage := ingress.NewSQLiteStorage(c.certStore, c.logger)
		if c.auditRecorder != nil {
			storage = storage.WithAuditRecorder(c.auditRecorder)
		}
		ingress.SetActiveCertStorage(storage)
		c.certStorage = ingress.NewSQLiteStorageRef()
	}
	return c
}

// Name implements reconcile.Controller.
func (c *Controller) Name() string { return "ingress" }

// Reconcile implements reconcile.Controller. It lists every desired
// service and every static site (store.StaticSite, the
// container-free bypass, migrations/0015_static_sites.sql), builds one.
func (c *Controller) Reconcile(ctx context.Context) (reconcile.Result, error) {
	c.refreshPublicHost(ctx)
	pass := ingress.BeginPass()
	holdPass := c.beginDeployHoldPass()
	c.issues.reset()
	c.listing.Store(&containerListing{})
	defer c.listing.Store(nil)
	c.attempts.Store(&attemptMemo{byService: map[string][]store.DeployAttempt{}})
	defer c.attempts.Store(nil)
	falling, routesLive := c.beginSleepPass()
	services, err := c.store.ListDesiredServices(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list desired services: %w", err)
	}
	c.useReleasedPorts(ctx, services)
	c.inspected.Store(docker.FetchInspectSet(ctx, c.runtime, c.localTargets(services)))
	defer c.inspected.Store(nil)
	staticSites, err := c.store.ListStaticSites(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list static sites: %w", err)
	}
	siteGates, err := c.staticSiteGates(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list static site gates: %w", err)
	}
	settings, err := c.store.GetIngressSettings(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: get ingress settings: %w", err)
	}
	if settings.TLSTerminatedUpstream {
		ingress.DefaultACMEFailures().ClearAll()
	}
	authByDomain, err := c.domainBasicAuthByDomain(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain basic auth: %w", err)
	}
	gateRequired, err := c.previewGateSet(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list gated previews: %w", err)
	}
	maintenanceByDomain, err := c.domainMaintenanceSet(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain maintenance: %w", err)
	}
	maintenanceSettings, err := c.domainMaintenanceSettings(ctx, time.Now())
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain maintenance settings: %w", err)
	}
	tlsCertOverrides, err := c.domainTLSCertOverrides(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain tls certs: %w", err)
	}
	registrySettings, err := c.store.GetRegistrySettings(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: get registry settings: %w", err)
	}
	statusPageSettings, err := c.store.GetStatusPageSettings(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: get status page settings: %w", err)
	}
	wafByDomain, err := c.domainWAFByDomain(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain waf: %w", err)
	}
	clientCerts, err := c.clientCertHosts(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain client certs: %w", err)
	}
	redirectByDomain, err := c.domainRedirectByDomain(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain redirects: %w", err)
	}
	errorPagesByDomain, err := c.domainErrorPagesByDomain(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain error pages: %w", err)
	}
	wellKnown, err := c.wellKnownFiles(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list well-known files: %w", err)
	}
	hiddenList, err := c.store.ListHiddenDomains(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list hidden domains: %w", err)
	}
	hiddenByDomain := make(map[string]bool, len(hiddenList))
	for _, d := range hiddenList {
		hiddenByDomain[d] = true
	}
	noindexPreviews, err := c.noindexPreviewSet(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list previews: %w", err)
	}
	bodyLimits, err := c.appBodyLimits(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list app body limits: %w", err)
	}
	upstreamOpts, err := c.appUpstreamOptions(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list app upstream options: %w", err)
	}
	lbConfigs, err := c.loadBalancerConfigs(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list load balancers: %w", err)
	}
	lbConfigs = c.withImplicitBalancers(services, lbConfigs)
	lbAdmin, err := c.lbAdminStates(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list load balancer admin states: %w", err)
	}
	readyByService, readyAt, err := c.applicationReadyByService(ctx, services)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: get application readiness: %w", err)
	}
	var lbPlans []lbPlan
	var remoteBlocks []remoteBlock
	c.tunnelTargets = c.tunnelTargets[:0]
	now := time.Now()

	var routes []ingress.ProxyRoute
	var maintenanceRoutes []ingress.MaintenanceRoute
	var redirectRoutes []ingress.RedirectRoute
	var holdRoutes []ingress.HoldRoute
	var wakeRoutes []ingress.WakeRoute
	woken := map[string]uint64{}
	sleepRows := c.sleepingApps(ctx, now, services)
	stableOn := c.stableSleepRoutes != nil && c.stableSleepRoutes(ctx)
	stableStates := map[string]ingress.StableState{}
	holdOn := c.deployHoldEnabled(ctx)
	liveDials := map[string]string{}
	sleeping := sleepRows.asleep
	showHoldReason := c.holdReasonGate != nil && c.holdReasonGate(ctx)
	claimedHosts := make(map[string]string, len(services)+len(staticSites)) // host -> owning service/static site, this pass only
	if err := c.reservePlatformHosts(ctx, claimedHosts, settings, registrySettings, statusPageSettings); err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list model hosts: %w", err)
	}
	canaries := c.activeCanaries(ctx, services)
	envDomainSets := c.environmentDomainSets(ctx)
	autoHosts := c.loadAutoHostnames(ctx, services, staticSites, envDomainSets)
	besideRules, err := ingress.LoadAutoBesideRules(ctx, c.store, now)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain access rules: %w", err)
	}
	besideOf := map[string][]string{} // automatic host -> the app's own domains it stays beside
	lazyFallback := c.lazyFallbackCerts(ctx)
	var lazyCertHosts []string
	maintenanceSettings, err = c.applySpendCaps(ctx, services, envDomainSets, settings.FallbackDomainsDisabled, func(name string) []string {
		return autoHosts.capped(name, claimedHosts)
	}, now, maintenanceByDomain, maintenanceSettings, wafByDomain)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: apply spend caps: %w", err)
	}
	c.ensurePreviewGates(ctx, gateRequired, previewGateTargets(services, staticSites, siteGates, envDomainSets), authByDomain, func(name string) (string, bool) {
		if settings.FallbackDomainsDisabled {
			return "", false
		}
		live, _ := autoHosts.hosts(name, claimedHosts)
		return live, live != ""
	})
	c.basicAuthHashes.retain(authByDomain)
	derived, primaryHosts := splitDerivedServices(services, envDomainSets)
	c.remoteDials.keep(services)
	for _, svc := range services {
		if store.IsCanaryService(svc.Name) {
			continue
		}
		configuredHosts := routedDomains(svc, envDomainSets)
		if len(configuredHosts) > 0 && gateRequired.covers(svc.Name) {
			// Fail closed: a gated preview host without its gate row stays unrouted until the row exists.
			if configuredHosts = gatedHostsOnly(configuredHosts, authByDomain); len(configuredHosts) == 0 {
				continue
			}
		}
		if derived[svc.Name] {
			// A per-deploy preview service must never claim a host its
			// primary app owns, whatever the service list order is.
			if kept := withoutHosts(configuredHosts, primaryHosts); len(kept) != len(configuredHosts) {
				if len(kept) == 0 {
					continue
				}
				configuredHosts = kept
			}
		}
		hosts := configuredHosts
		fallbackHost := ""
		var previousFallbacks []string
		if besideRules.ServesBeside(svc, configuredHosts, settings, gateRequired.covers(svc.Name)) {
			fallbackHost, previousFallbacks = autoHosts.beside(svc.Name, claimedHosts, configuredHosts)
			auto := withAutoHost(fallbackHost, previousFallbacks)
			if slices.ContainsFunc(configuredHosts, func(h string) bool { return hiddenByDomain[h] }) {
				for _, h := range auto {
					hiddenByDomain[h] = true
				}
			}
			for _, h := range auto {
				besideOf[h] = configuredHosts
			}
			hosts = append(slices.Clone(configuredHosts), auto...)
		}
		if len(hosts) == 0 {
			// No operator-configured domain: fall back to a zero-config
			// sslip.io URL when this control plane's own APP_PUBLIC_HOST
			// is a real, publicly routable IP (ingress.FallbackDomain's
			// own doc comment covers every case this degrades to "no
			// route" for). Never persisted to svc.Domains: it's
			// re-derived identically every pass from svc.Name and
			// c.publicHost, and none of the domain-scoped features below
			// (basic auth, WAF, BYO TLS, maintenance mode, the DNS-check
			// endpoint) make sense for a hostname nobody configured.
			if settings.FallbackDomainsDisabled || !ingress.ServesHTTP(svc) {
				continue
			}
			fallbackHost, previousFallbacks = autoHosts.routable(svc.Name, claimedHosts, gateRequired.covers(svc.Name), authByDomain)
			if hosts = withAutoHost(fallbackHost, previousFallbacks); len(hosts) == 0 {
				continue
			}
		}
		if owner, host, dup := firstDuplicateHost(svc.Name, hosts, claimedHosts); dup {
			// store.SaveDesiredService now rejects a save
			// that would create this situation for any service written
			// after that change landed, so reaching this branch means
			// either data written before the constraint existed, or a
			// direct write that bypassed SaveDesiredService. Either way,
			// this pass must still never build two routes for the same
			// host: skip the loser and say so loudly, rather than
			// silently letting Caddy's own last-match-wins matcher
			// evaluation decide.
			c.logger.WarnContext(ctx, "ingress: service claims a domain another service already routed this pass, skipping; internal/store's service_domains uniqueness constraint should prevent this for any service saved since that constraint landed, this is a defense-in-depth guard for pre-existing data",
				slog.String("service", svc.Name),
				slog.String("domain", host),
				slog.String("already_routed_to", owner),
			)
			if isPlatformOwner(owner) {
				c.issues.note(host, store.DomainCondTargetUnavailable, store.DomainConditionDropped,
					"this hostname belongs to the "+owner+", so app "+svc.Name+" is not routed on it")
			}
			continue
		}
		// After the duplicate check, so a preview never hides a host another app owns.
		noindexPreviews.hide(svc, hosts, hiddenByDomain)
		// Only a fallback that wins its host is issued lazily; a user domain
		// of the same name stays eager.
		if fallbackHost != "" && lazyFallback {
			lazyCertHosts = append(lazyCertHosts, fallbackHost)
		}
		// An earlier name keeps its stored certificate but never orders one unasked.
		lazyCertHosts = append(lazyCertHosts, previousFallbacks...)

		// A domain in maintenance mode is routed unconditionally, with
		// no dependency on dialForService: "intentionally unavailable
		// right now" must hold even for a service with zero running
		// containers, unlike every other route kind here, which needs a
		// real backend to dial. Only the remaining, non-maintenance
		// hosts still go through the ordinary dial-required path below.
		maintenanceHosts, remainingHosts := splitMaintenanceHosts(hosts, maintenanceByDomain)
		plainMaintenance, gatedMaintenance := splitMaintenanceBypass(svc, maintenanceHosts, maintenanceSettings)
		for _, host := range maintenanceHosts {
			claimedHosts[host] = svc.Name
		}
		maintenanceRoutes = append(maintenanceRoutes, maintenancePages(plainMaintenance, maintenanceSettings)...)

		// A redirect, like maintenance mode, needs no running backend:
		// checked second, after maintenance, so a domain with both
		// configured stays down for maintenance rather than also
		// redirecting. This is a deliberate precedence choice, not an
		// arbitrary one: "temporarily unavailable" is a stronger,
		// more urgent signal than "permanently moved" (maintenance mode
		// is something an operator actively flips on to take a domain
		// out of rotation right now, while a redirect can easily be a
		// stale leftover from an earlier migration that nobody removed).
		for _, host := range remainingHosts {
			redirect, redirected := redirectByDomain[host]
			if !redirected {
				continue
			}
			claimedHosts[host] = svc.Name
			redirectRoutes = append(redirectRoutes, ingress.RedirectRoute{
				Hosts:      []string{host},
				TargetURL:  redirect.TargetURL,
				StatusCode: redirect.StatusCode,
			})
		}
		activeHosts := excludeRedirectedHosts(remainingHosts, redirectByDomain)
		if len(activeHosts) == 0 && len(gatedMaintenance) == 0 {
			continue
		}

		_, balancedApp := lbConfigs[svc.Name]
		_, tunedUpstream := upstreamOpts[svc.Name]
		stable := stableOn && sleepRows.enabled[svc.Name] && !balancedApp && !tunedUpstream && len(gatedMaintenance) == 0 && len(activeHosts) > 0 &&
			(canaries[svc.Name].release.ServiceName == "" || canaries[svc.Name].release.Weight <= 0)
		// A stable app keeps both chains in its config, so sleep and wake only change the live map.
		stableBoth := func(dial string, asleep bool) {
			stableStates[svc.Name] = ingress.StableState{Asleep: asleep, Dial: dial}
			svcRoutes := c.routesForService(ctx, activeHosts, dial, authByDomain, wafByDomain, errorPagesByDomain, hiddenByDomain)
			for i := range svcRoutes {
				svcRoutes[i].Stable = svc.Name
				svcRoutes[i].DeployHold = deployHoldFor(holdOn, svc)
				svcRoutes[i].MaxBodyBytes = bodyLimits[svc.Name]
			}
			routes = append(routes, svcRoutes...)
			wr := c.wakeRoutesFrom(svc.Name, svcRoutes)
			for i := range wr {
				wr[i].Stable = true
			}
			wakeRoutes = append(wakeRoutes, wr...)
		}

		if (sleeping[svc.Name] || sleepRows.stacked[svc.Name]) && (svc.Suspended || falling[svc.Name]) {
			// A stopped app frees its port, so never wake it onto the old address.
			c.remoteDials.forget(svc.Name)
			c.remoteDials.forgetLocal(svc.Name)
			c.remoteDials.forgetPool(svc.Name)
			maintenanceRoutes = append(maintenanceRoutes, maintenancePages(gatedMaintenance, maintenanceSettings)...)
			if len(activeHosts) > 0 {
				for _, host := range activeHosts {
					claimedHosts[host] = svc.Name
				}
				if stable {
					stableBoth("", true)
					continue
				}
				wakeRoutes = append(wakeRoutes, c.guardedWakeRoutes(ctx, svc.Name, activeHosts, authByDomain, wafByDomain, hiddenByDomain)...)
			}
			continue
		}

		// Taken before dialing, so only a wake already marked can be cleared by this backend.
		wake, wakeAt, waking := c.waking(svc.Name)
		if holdPass.Has(svc.Name) {
			// The deploy stopped the old release, so its remembered address must not end the hold.
			c.remoteDials.forgetLocal(svc.Name)
			c.remoteDials.forget(svc.Name)
			c.remoteDials.forgetPool(svc.Name)
		}
		var lb *ingress.LBRoute
		var dial string
		var ok bool
		if lbCfg, balanced := lbConfigs[svc.Name]; balanced {
			plan := c.planLoadBalancer(ctx, svc, lbCfg, lbAdmin[svc.Name], now)
			lbPlans = append(lbPlans, plan)
			if lb, ok = plan.route, plan.route != nil; ok {
				dial = lb.Upstreams[0]
			}
		} else if !c.isLocalNode(svc.NodeID) {
			var why string
			if sleeping[svc.Name] || sleepRows.stacked[svc.Name] {
				c.remoteDials.forget(svc.Name)
			}
			if dial, why, ok = c.dialForRemoteService(ctx, svc, readyByService[svc.Name]); !ok && why != "" {
				remoteBlocks = append(remoteBlocks, remoteBlock{Service: svc.Name, NodeID: svc.NodeID, Hosts: activeHosts, Why: why})
			}
		} else {
			if sleeping[svc.Name] || sleepRows.stacked[svc.Name] {
				c.remoteDials.forgetLocal(svc.Name)
			}
			dial, ok = c.dialForService(ctx, svc, readyByService[svc.Name] && c.readyForNewestAttempt(ctx, svc.Name, readyAt[svc.Name]))
		}
		if !ok {
			// No backend to bypass to: the gated hosts still get the page.
			maintenanceRoutes = append(maintenanceRoutes, maintenancePages(gatedMaintenance, maintenanceSettings)...)
			// A wake in progress stays on its wake route, never the hold page, also after a restart lost the mark.
			if _, _, late := c.waking(svc.Name); late || (sleepRows.recent[svc.Name] && !svc.Suspended) {
				c.remoteDials.forgetLocal(svc.Name)
				c.remoteDials.forget(svc.Name)
				for _, host := range activeHosts {
					claimedHosts[host] = svc.Name
				}
				if stable {
					stableBoth("", false)
					continue
				}
				wakeRoutes = append(wakeRoutes, c.guardedWakeRoutes(ctx, svc.Name, activeHosts, authByDomain, wafByDomain, hiddenByDomain)...)
				continue
			}
			if !balancedApp && len(activeHosts) > 0 && c.deployHeld(holdOn, svc) {
				// Between two releases: wait behind the host's own access checks, not the 503 page.
				for _, host := range activeHosts {
					claimedHosts[host] = svc.Name
				}
				svcRoutes := c.routesForService(ctx, activeHosts, "", authByDomain, wafByDomain, errorPagesByDomain, hiddenByDomain)
				for i := range svcRoutes {
					svcRoutes[i].DeployHold = &ingress.DeployHoldRoute{App: svc.Name, Only: true}
					svcRoutes[i].MaxBodyBytes = bodyLimits[svc.Name]
				}
				routes = append(routes, svcRoutes...)
				continue
			}
			if len(configuredHosts) > 0 {
				var held []string
				for _, host := range activeHosts {
					if c.holds.Held(host, now) {
						held = append(held, host)
						claimedHosts[host] = svc.Name
					}
				}
				if len(held) > 0 {
					var reason ingress.HoldReason
					if showHoldReason {
						reason = c.holdReason(ctx, svc)
					}
					holdRoutes = append(holdRoutes, ingress.HoldRoute{Hosts: held, Reason: reason})
				}
			}
			continue
		}
		liveDials[svc.Name] = dial
		if lb == nil {
			lb = c.canaryRoute(ctx, dial, canaries[svc.Name], readyByService)
		}
		if lb == nil && c.isLocalNode(svc.NodeID) {
			if _, balanced := lbConfigs[svc.Name]; !balanced {
				lb = c.failoverRoute(ctx, svc, dial)
			}
		}
		if waking && !svc.Suspended && c.freshAfterWake(ctx, svc, dial, wakeAt, readyAt[svc.Name]) {
			woken[svc.Name] = wake
		}
		for _, host := range activeHosts {
			claimedHosts[host] = svc.Name
			c.holds.Routed(host, now)
		}
		skew := c.nextSkewFor(ctx, svc, dial, now)
		if stable && lb == nil && len(skew) == 0 {
			stableBoth(dial, false)
			continue
		}
		svcRoutes := c.routesForService(ctx, activeHosts, dial, authByDomain, wafByDomain, errorPagesByDomain, hiddenByDomain)
		gatedRoutes, fallback := c.gatedMaintenanceRoutes(ctx, svc, gatedMaintenance, dial, maintenanceSettings, domainFeatures{
			auth: authByDomain, waf: wafByDomain, errorPages: errorPagesByDomain, hidden: hiddenByDomain,
		})
		maintenanceRoutes = append(maintenanceRoutes, maintenancePages(fallback, maintenanceSettings)...)
		svcRoutes = append(svcRoutes, gatedRoutes...)
		for i := range svcRoutes {
			svcRoutes[i].NextSkew = skew
			svcRoutes[i].LB = lb
			if lb == nil {
				svcRoutes[i].DeployHold = deployHoldFor(holdOn, svc)
			}
			svcRoutes[i].MaxBodyBytes = bodyLimits[svc.Name]
		}
		routes = append(routes, svcRoutes...)
	}

	// claimedHosts names the app behind each route so far; standalone domains come after.
	for i := range routes {
		if len(routes[i].Hosts) == 0 {
			continue
		}
		if o, ok := upstreamOpts[claimedHosts[routes[i].Hosts[0]]]; ok {
			routes[i].UpstreamProtocol, routes[i].MaxInFlight = o.Protocol, o.MaxInFlight
		}
	}

	gatedApps, err := c.loginGatedApps(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list login gated apps: %w", err)
	}
	standalonePlan, err := c.standaloneRoutes(ctx, services, readyByService, claimedHosts, domainFeatures{
		loginGated: gatedApps, upstream: upstreamOpts,
		auth: authByDomain, maintenance: maintenanceByDomain, redirects: redirectByDomain,
		waf: wafByDomain, errorPages: errorPagesByDomain, hidden: hiddenByDomain,
		maintenanceSettings: maintenanceSettings,
	})
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list standalone domains: %w", err)
	}
	routes = append(routes, standalonePlan.routes...)
	maintenanceRoutes = append(maintenanceRoutes, standalonePlan.maintenance...)
	redirectRoutes = append(redirectRoutes, standalonePlan.redirects...)

	// Per-domain traffic controls (controller_policies.go), after every
	// app route exists so forwarders can resolve other apps' dials.
	if routes, err = c.applyTrafficPolicies(ctx, routes, claimedHosts, settings, tlsCertOverrides, sleeping,
		gatedApps, loginGatedHosts(gatedApps, services, envDomainSets, claimedHosts)); err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain traffic policies: %w", err)
	}
	routes = c.applyAbusePolicies(ctx, routes, claimedHosts, settings)
	if routes, err = c.applyAuthGates(ctx, routes, loginGatedHosts(gatedApps, services, envDomainSets, claimedHosts)); err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain auth gates: %w", err)
	}
	if routes, err = c.applyDomainLimits(ctx, routes, besideOf); err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain limits: %w", err)
	}
	if routes, err = c.applyDomainTuning(ctx, routes); err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain tuning: %w", err)
	}
	if wakeRoutes, err = c.applyAuthGatesToWake(ctx, wakeRoutes, loginGatedHosts(gatedApps, services, envDomainSets, claimedHosts)); err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain auth gates: %w", err)
	}
	attachPreviewGuests(routes, wakeRoutes, c.previewGuestGates(ctx))
	keyGates, err := c.appKeyGates(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list domain key gates: %w", err)
	}
	routes, wakeRoutes = attachAppKeys(routes, keyGates), attachWakeAppKeys(wakeRoutes, keyGates)
	wakeRoutes = c.applyAsleepPolicies(ctx, wakeRoutes, asleepAccess{basicAuth: authByDomain, waf: wafByDomain, hidden: hiddenByDomain}, settings, tlsCertOverrides)

	var staticRoutes []ingress.StaticRoute
	for _, site := range staticSites {
		// A static preview of a login gated app cannot be gated: not routed.
		if _, gated := gatedApps[site.Name]; gated {
			continue
		}
		deployHost := ""
		var previousDeployHosts []string
		if !settings.FallbackDomainsDisabled {
			deployHost, previousDeployHosts = autoHosts.hosts(site.Name, claimedHosts)
		}
		if len(site.Domains) > 0 && gateRequired.covers(site.Name) {
			if site.Domains = gatedHostsOnly(site.Domains, authByDomain); len(site.Domains) == 0 {
				continue
			}
		}
		if len(site.Domains) == 0 {
			// Same zero-config hostname a container service gets, derived each
			// pass and never persisted, so a published site is reachable at once.
			if settings.FallbackDomainsDisabled {
				continue
			}
			live, previous := autoHosts.routable(site.Name, claimedHosts, siteGates[site.Name] == nil && gateRequired.covers(site.Name), authByDomain)
			if site.Domains = withAutoHost(live, previous); len(site.Domains) == 0 {
				continue
			}
			lazyCertHosts = append(lazyCertHosts, previous...)
		}
		if owner, host, dup := firstDuplicateHost(site.Name, site.Domains, claimedHosts); dup {
			// Mirrors the container-service guard above: store.SaveStaticSite
			// (migrations/0015) already rejects a save that would create
			// this situation, this is the same defense-in-depth for
			// pre-existing data, now covering the cross-table case too (a
			// static site and a container service claiming the same
			// host).
			c.logger.WarnContext(ctx, "ingress: static site claims a domain another service or static site already routed this pass, skipping",
				slog.String("static_site", site.Name),
				slog.String("domain", host),
				slog.String("already_routed_to", owner),
			)
			continue
		}
		for _, host := range site.Domains {
			claimedHosts[host] = site.Name
		}
		rules, rulesErr := staticroutes.LoadSidecar(site.RootDir)
		if rulesErr != nil {
			c.logger.WarnContext(ctx, "ingress: static site routing rules unreadable, serving files without them",
				slog.String("static_site", site.Name), slog.String("error", rulesErr.Error()))
		}
		siteGate := siteGates[site.Name]
		siteStart := len(staticRoutes)
		proxies := c.staticProxies(ctx, site.Name, rules, services, readyByService, readyAt)
		staticRoutes = append(staticRoutes, c.staticRoutesFor(ctx, site, rules, authByDomain, siteGate, proxies)...)
		deployAuth, deployOK := c.deployGate(ctx, site, authByDomain, siteGate)
		if deployOK {
			staticRoutes = append(staticRoutes, c.staticDeployRoutes(ctx, site, deployHost, deployAuth, claimedHosts)...)
			for _, h := range previousDeployHosts {
				old := c.staticDeployRoutes(ctx, site, h, deployAuth, claimedHosts)
				staticRoutes = append(staticRoutes, old...)
				for _, r := range old {
					lazyCertHosts = append(lazyCertHosts, r.Hosts...)
				}
			}
		}
		noindexPreviews.hideStatic(site.Name, staticRoutes[siteStart:])
	}

	staticRoutes = append(staticRoutes, c.staticCandidateRoutes(ctx, claimedHosts)...)
	staticRoutes = dropKeyedStatic(staticRoutes, keyGates)

	// Platform primary domain (store.IngressSettings.PrimaryDomain): one
	// more reverse-proxy route to the control plane's own dashboard,
	// participating in the exact same claimedHosts dedup and the exact
	// same TLS automation policy set as every app/static-site route
	// above (ACME if enabled, internal issuer otherwise). Requires both
	// a configured PrimaryDomain and WithDashboardDial having been set;
	// either missing means no dashboard route this pass, the same
	// "fails closed, not an error" shape a service with no running
	// container already has.
	if settings.PrimaryDomain != "" && c.dashboardDial != "" {
		if owner, host, dup := firstDuplicateHost(dashboardRouteOwner, []string{settings.PrimaryDomain}, claimedHosts); dup {
			c.logger.WarnContext(ctx, "ingress: platform primary domain is already routed to a service or static site, skipping the dashboard route",
				slog.String("domain", host),
				slog.String("already_routed_to", owner),
			)
		} else {
			claimedHosts[settings.PrimaryDomain] = dashboardRouteOwner
			routes = append(routes, ingress.ProxyRoute{
				Hosts:          []string{settings.PrimaryDomain},
				BackendDial:    c.dashboardDial,
				RequestHeaders: controlPlaneHopHeaders(),
			})
		}
	}

	// Built-in registry (store.RegistrySettings): one more reverse-proxy
	// route, the exact same shape the dashboard route above has (plain
	// TLS termination, no basic_auth handler, since the registry
	// container enforces its own htpasswd auth). Requires both a
	// configured Host and WithRegistryDial having been set; either
	// missing means no registry route this pass, the same "fails closed"
	// shape the dashboard route already establishes.
	if registrySettings.Enabled && registrySettings.Host != "" && c.registryDial != "" {
		if owner, host, dup := firstDuplicateHost(registryRouteOwner, []string{registrySettings.Host}, claimedHosts); dup {
			c.logger.WarnContext(ctx, "ingress: built-in registry host is already routed to a service or static site, skipping the registry route",
				slog.String("domain", host),
				slog.String("already_routed_to", owner),
			)
		} else {
			claimedHosts[registrySettings.Host] = registryRouteOwner
			routes = append(routes, ingress.ProxyRoute{
				Hosts:       []string{registrySettings.Host},
				BackendDial: c.registryDial,
			})
		}
	}

	// Status page custom domain: dials the dashboard backend, since
	// StatusHostHandler disambiguates by Host within this same process.
	if statusPageSettings.Enabled && statusPageSettings.CustomDomain != "" && c.dashboardDial != "" {
		if owner, host, dup := firstDuplicateHost(statusPageRouteOwner, []string{statusPageSettings.CustomDomain}, claimedHosts); dup {
			c.logger.WarnContext(ctx, "ingress: status page custom domain is already routed to a service or static site, skipping the status page route",
				slog.String("domain", host),
				slog.String("already_routed_to", owner),
			)
			c.issues.note(host, store.DomainCondTargetUnavailable, store.DomainConditionDropped,
				"the status page is not routed on this host because it is already routed elsewhere")
		} else {
			claimedHosts[statusPageSettings.CustomDomain] = statusPageRouteOwner
			// First, because the proxy takes the first match and a wildcard app route would capture this exact host.
			routes = append([]ingress.ProxyRoute{{
				Hosts:          []string{statusPageSettings.CustomDomain},
				BackendDial:    c.dashboardDial,
				RequestHeaders: controlPlaneHopHeaders(),
			}}, routes...)
		}
	}

	modelRoutes, err := c.modelRoutes(ctx, claimedHosts)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list model hosts: %w", err)
	}
	routes = append(routes, modelRoutes...)

	previousDashboard, previousTunnelled, err := c.previousDashboardRoutes(ctx, claimedHosts, services, staticSites, standalonePlan)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list previous dashboard hosts: %w", err)
	}
	routes = append(routes, previousDashboard...)

	streamRoutes, err := c.streamRoutes(ctx, services, gatedApps)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("ingress: list app streams: %w", err)
	}

	dnsProviders, fromHub := c.resolveDNSProviders(ctx)
	dnsProvider, dnsProviderFor := c.dnsProviderPicker(ctx, dnsProviders)
	acmeOn := !settings.TLSTerminatedUpstream && settings.EffectiveACMEEnabled()
	// dnsGap says why a host cannot use DNS-01 this pass, or "" when it can.
	dnsGap := func(string) string { return "" }
	var dnsAllowed func(string) bool
	switch {
	case dnsProvider == nil:
		dnsGap = func(string) string { return "DNS provider credential missing" }
		c.noteMissingDNS01(ctx, claimedHosts, acmeOn)
	case fromHub:
		dnsAllowed = func(host string) bool { return c.hubManages(ctx, host) }
		if c.hubDNSTokenFor != nil {
			dnsProviderFor = c.hubProviderPicker(ctx)
			dnsAllowed = func(host string) bool { return c.hubManages(ctx, host) && dnsProviderFor(host) != nil }
		}
		dnsGap = func(host string) string {
			if dnsAllowed(host) {
				return ""
			}
			return "the connected Cloudflare account does not manage this zone"
		}
		c.noteUnmanagedDNS01(ctx, claimedHosts, acmeOn, dnsAllowed)
	}
	for host, why := range standalonePlan.unrouted {
		if !c.issues.has(host, store.DomainConditionDropped) {
			c.issues.note(host, store.DomainCondTargetUnavailable, store.DomainConditionDropped, why)
		}
	}

	routesOpts := ingress.RoutesOptions{
		ServerName:           c.serverName,
		ListenAddr:           c.listenAddr,
		HTTPPort:             httpPortFromAddr(c.httpListenAddr),
		HTTPRedirect:         c.httpRedirect && !settings.TLSTerminatedUpstream,
		PublicHTTPSPort:      settings.PublicHTTPSPort,
		FallbackCertLifetime: fallbackLifetimeString(c.fallbackCertLifetime),
		LazyCertHosts:        lazyCertHosts,
		PlainHTTP:            settings.TLSTerminatedUpstream,
		HTTPBindHost:         hostFromAddr(c.httpListenAddr),
		Routes:               routes,
		StaticRoutes:         staticRoutes,
		MaintenanceRoutes:    maintenanceRoutes,
		HoldRoutes:           holdRoutes,
		WakeRoutes:           wakeRoutes,
		Inherited:            c.inherited,
		Hardening:            c.hardening,
		RedirectRoutes:       redirectRoutes,
		RouteCheck:           c.routeCheck,
		TLS:                  true,
		AdminListen:          c.adminListen,
		StorageDir:           c.storageDir,
		CertStorage:          c.certStorage,
		ACMEEnabled:          settings.EffectiveACMEEnabled(),
		ACMEEmail:            settings.ACMEEmail,
		ACMEDirectoryURL:     settings.ACMEDirectoryURL,
		DNSProvider:          dnsProvider,
		DNSProviderFor:       dnsProviderFor,
		DNS01AllHosts:        c.dns01AllHostsOn(ctx),
		DNS01Allowed:         dnsAllowed,
		PreviewWildcard:      c.previewWildcardFor(ctx, dnsGap),
		LANDomain:            c.lanDomainFor(ctx, dnsGap),
		TLSCertificates:      tlsCertOverrides,
		ClientCerts:          clientCerts,
		RequestStats:         c.requestStats,
		HostApps:             appHostOwners(claimedHosts),
		Firewall:             c.firewall,
		TunnelClient:         tunnelpeer.Enabled(),
		Streams:              streamRoutes,
		WellKnown:            wellKnown,
	}
	routesOpts.InternalTLSHosts = append(c.upstreamTLSHosts(ctx, settings.PrimaryDomain), c.publishedTunnelHosts(ctx, services)...)
	routesOpts.InternalTLSHosts = append(routesOpts.InternalTLSHosts, previousTunnelled...)
	libSettings := c.tlsLibrarySettingsNow(ctx)
	routesOpts.TLSLibrary = c.tlsLibraryCerts(ctx, libSettings)
	auto := c.newAutoDNS01(ctx, settings, dnsProvider, ownCertHosts(tlsCertOverrides, routesOpts.TLSLibrary))
	// Every hub account is the same provider, so detection needs no pick there.
	if auto != nil && !fromHub {
		auto.pick = dnsProviderFor
	}
	routesOpts.InternalTLSHosts = c.applyReach(ctx, claimedHosts, routesOpts.InternalTLSHosts, auto)
	// After applyReach, so a DNS-01 it just detected applies to this pass.
	routesOpts.DNS01Hosts = c.orderableDNS01(ctx, c.perHostDNS01(ctx, claimedHosts), auto)
	routesOpts.InternalSuffixes = c.internalSuffixesNow(ctx)
	routesOpts.TLSLibrarySkipACME, routesOpts.TLSLibraryOCSPStapling = libSettings.SkipACME, libSettings.OCSPStapling
	cfg, err := ingress.BuildRoutesConfig(routesOpts)
	if err != nil {
		return notReady("BuildConfigFailed", err), fmt.Errorf("ingress: build config: %w", err)
	}
	// One publish per pass, after the build, so uploads and this pass's library
	// hosts share one keep set and neither prunes the other.
	c.publishCustomCerts(ctx, append(slices.Clone(tlsCertOverrides), cfg.LibraryServed()...))

	c.publishRequestHostOwners(claimedHosts)
	// Merged before the apply so new switch routes find their state; exact after it.
	ingress.MergeStableBackends(stableStates)
	cfg, droppedTuning, err := c.applyWithTuningFallback(ctx, routesOpts, cfg)
	if err != nil {
		return notReady("ApplyFailed", err), fmt.Errorf("ingress: apply config: %w", err)
	}
	ingress.PublishStableBackends(stableStates)
	ingress.PublishBackends(routesOpts.Routes, routesOpts.HoldRoutes, routesOpts.WakeRoutes)
	ingress.PublishRootOwners(routesOpts.Routes, appHostOwners(claimedHosts), routesOpts.RedirectRoutes)
	for app, dial := range liveDials {
		holdPass.Release(app, dial)
	}
	routesLive()
	c.wokenAfterApply(woken)
	ingress.EndPass(pass)
	for _, host := range droppedTuning {
		c.issues.note(host, store.DomainCondTuningDropped, store.DomainConditionDegraded, "proxy tuning was rejected by the ingress and is not applied; change or clear it")
	}

	if c.servedHosts != nil {
		if err := c.servedHosts.ReplaceServedHosts(ctx, ingress.ServedHosts(cfg)); err != nil {
			c.logger.Warn("ingress: record served hosts failed", slog.String("error", err.Error()))
		}
	}

	c.recordLoadBalancers(lbPlans, lbConfigs)

	total := len(routes) + len(staticRoutes) + len(maintenanceRoutes) + len(redirectRoutes)
	reason := fmt.Sprintf("Routed%dServices", total)
	message := fmt.Sprintf("%d service(s)/static site(s) with domains are routed (%d with a running backend, %d served directly, %d in maintenance mode, %d redirected)", total, len(routes), len(staticRoutes), len(maintenanceRoutes), len(redirectRoutes))
	if len(holdRoutes) > 0 {
		message += fmt.Sprintf(", %d answering 503 while their backend restarts", len(holdRoutes))
	}
	conditions := []reconcile.Condition{{
		Type:    reconcile.ConditionTypeReady,
		Status:  reconcile.ConditionTrue,
		Reason:  reason,
		Message: message,
	}}
	c.recordDomainConditions(ctx)
	if dropped := c.issues.droppedHosts(); len(dropped) > 0 {
		conditions[0].Status = reconcile.ConditionFalse
		conditions[0].Reason = reasonDomainsDropped
		conditions[0].Message = fmt.Sprintf("%d domain(s) are not routed this pass (%s); %s", len(dropped), strings.Join(dropped, ", "), message)
	} else if len(droppedTuning) > 0 {
		conditions[0].Status = reconcile.ConditionFalse
		conditions[0].Reason = reasonTuningDropped
		conditions[0].Message = fmt.Sprintf("proxy tuning was rejected and not applied for %s; %s", strings.Join(droppedTuning, ", "), message)
	}
	if cond := lbCondition(lbPlans); cond != nil {
		conditions = append(conditions, *cond)
	}
	c.syncTunnels(ctx)
	cond := crossNodeIngressCondition(remoteBlocks)
	if tun := agentTunnelCondition(c.tunnelTargets); cond == nil {
		cond = tun
	} else if tun != nil {
		// One condition type per result: the blocked state wins but still names what the tunnel carries.
		cond.Message += "; " + tun.Message
	}
	if cond != nil {
		conditions = append(conditions, *cond)
	}
	if cond := standalonePlan.condition(); cond != nil {
		conditions = append(conditions, *cond)
	}
	return reconcile.Result{Conditions: conditions}, nil
}

// hostFromAddr is addr's host part, empty for ":80" or an unparseable addr.
func hostFromAddr(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	return host
}

// httpPortFromAddr extracts the numeric port from addr (a Caddy-style
// network address, e.g. ":80" or "0.0.0.0:8080") for
// ingress.RoutesOptions.HTTPPort. An unparseable addr degrades to 0
// (ingress.RoutesOptions.HTTPPort's own "keep Caddy's default" zero
// value) rather than erroring: this is best-effort port derivation, not
// address validation, which WithHTTPListenAddr's caller already owns.
func httpPortFromAddr(addr string) int {
	_, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return 0
	}
	return port
}

// firstDuplicateHost reports the first of domains already present in
// claimed (owned by a resource other than name), if any. Shared by both
// container services and static sites (Reconcile calls it once per
// resource kind against the same claimedHosts map), since the conflict
// it guards against, migrations/0015's own comment explains, is no
// longer confined to one table: a static site and a container service
// must never both route the same host either. See Reconcile's own
// comment for why this check exists as a defense-in-depth guard on top
// of store.SaveDesiredService's and store.SaveStaticSite's own
// domain-uniqueness enforcement.
func firstDuplicateHost(name string, domains []string, claimed map[string]string) (owner, host string, dup bool) {
	for _, h := range domains {
		if o, ok := claimed[h]; ok && o != name {
			return o, h, true
		}
	}
	return "", "", false
}

// resolveDNSProviders returns every DNS-01 provider that is enabled with usable
// credentials, in precedence order: Cloudflare, Route53, Google Cloud, then the
// token providers. The first one serves hosts whose zone is not known. The Cloudflare
// hub token is the last choice, and fromHub reports that it was used.
func (c *Controller) resolveDNSProviders(ctx context.Context) (list []ingress.DNS01Provider, fromHub bool) {
	for _, resolve := range []func(context.Context) ingress.DNS01Provider{
		c.resolveCloudflareDNSProvider, c.resolveRoute53DNSProvider, c.resolveGoogleCloudDNSProvider,
	} {
		// Without a zone lookup only the first can be used, so no other credential is read.
		if len(list) > 0 && c.dnsZone == nil {
			return list, false
		}
		if p := resolve(ctx); p != nil {
			list = append(list, p)
		}
	}
	if len(list) == 0 || c.dnsZone != nil {
		list = append(list, c.resolveTokenDNSProviders(ctx)...)
	}
	if len(list) > 0 || c.hubDNSToken == nil || c.otherDNSProviderEnabled(ctx) {
		return list, false
	}
	if p := c.resolveHubDNSProvider(ctx); p != nil {
		return []ingress.DNS01Provider{p}, true
	}
	return nil, false
}

// otherDNSProviderEnabled is true when a provider was enabled on purpose, readable or not, so a
// broken credential never moves its hosts to the hub account. An unreadable setting counts too.
func (c *Controller) otherDNSProviderEnabled(ctx context.Context) bool {
	if s, err := c.store.GetCloudflareDNSSettings(ctx); err != nil || s.Enabled {
		return true
	}
	if s, err := c.store.GetRoute53DNSSettings(ctx); err != nil || s.Enabled {
		return true
	}
	if s, err := c.store.GetGoogleCloudDNSSettings(ctx); err != nil || s.Enabled {
		return true
	}
	flags, ok := c.store.(interface {
		GetDNSTokenProviderEnabled(ctx context.Context, provider string) (bool, error)
	})
	return ok && slices.ContainsFunc(dnszones.TokenProviders, func(name string) bool {
		enabled, err := flags.GetDNSTokenProviderEnabled(ctx, name)
		return err != nil || enabled
	})
}

// hubManages reports that the connected Cloudflare account serves host's zone; unknown counts as no.
func (c *Controller) hubManages(ctx context.Context, host string) bool {
	return c.dnsZone != nil &&
		c.dnsZone(ctx, dnszones.ProviderCloudflare, strings.TrimPrefix(strings.ToLower(host), "*.")) == domainreach.ZoneManaged
}

// hubProviderPicker returns the provider holding the token of the account with host's zone, asked
// once per host. Nil means no account answered, and the caller must not use another one.
func (c *Controller) hubProviderPicker(ctx context.Context) func(host string) ingress.DNS01Provider {
	picked := map[string]ingress.DNS01Provider{}
	return func(host string) ingress.DNS01Provider {
		key := strings.TrimPrefix(strings.ToLower(host), "*.")
		if p, ok := picked[key]; ok {
			return p
		}
		var p ingress.DNS01Provider
		token, err := c.hubDNSTokenFor(ctx, key)
		switch {
		case err != nil:
			c.logger.WarnContext(ctx, "ingress: no cloudflare account could be chosen, the host is kept off DNS-01 this pass", slog.String("host", key))
		case token != "":
			p = ingress.CloudflareDNSProvider{Name: dnszones.ProviderCloudflare, APIToken: token}
		}
		picked[key] = p
		return p
	}
}

// resolveHubDNSProvider fails to nil like the others, so a hub problem never blocks the pass.
func (c *Controller) resolveHubDNSProvider(ctx context.Context) ingress.DNS01Provider {
	if c.hubDNSToken == nil {
		return nil
	}
	token, err := c.hubDNSToken(ctx)
	if err != nil {
		// The cause stays out of the log because it comes from the credential path.
		c.logger.WarnContext(ctx, "ingress: read cloudflare hub token failed, it is not used for DNS-01 this pass")
		return nil
	}
	if token == "" {
		return nil
	}
	return ingress.CloudflareDNSProvider{Name: dnszones.ProviderCloudflare, APIToken: token}
}

// resolveTokenDNSProviders returns the enabled token providers; a bad
// credential must not block the whole reconcile, same as the others.
func (c *Controller) resolveTokenDNSProviders(ctx context.Context) (list []ingress.DNS01Provider) {
	flags, ok := c.store.(interface {
		GetDNSTokenProviderEnabled(ctx context.Context, provider string) (bool, error)
	})
	if c.tokenDNSCreds == nil || !ok {
		return nil
	}
	for _, name := range dnszones.TokenProviders {
		enabled, err := flags.GetDNSTokenProviderEnabled(ctx, name)
		if err != nil {
			c.logger.WarnContext(ctx, "ingress: get dns provider settings failed, wildcard domains will not get DNS-01 this pass", slog.String("provider", name), slog.String("error", err.Error()))
			continue
		}
		if !enabled {
			continue
		}
		cred, err := c.tokenDNSCreds.Resolve(ctx, store.DNSTokenSecretsKey(name), store.DNSTokenEnvKey)
		if err != nil || cred == "" {
			continue
		}
		list = append(list, ingress.TokenDNSProvider{Name: name, Credential: cred})
	}
	return list
}

// resolveGoogleCloudDNSProvider follows the same fail-to-nil rule as the
// other providers: a bad key must not block the whole reconcile.
func (c *Controller) resolveGoogleCloudDNSProvider(ctx context.Context) ingress.DNS01Provider {
	if c.gcdKeys == nil {
		return nil
	}
	settings, err := c.store.GetGoogleCloudDNSSettings(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: get google cloud dns settings failed, wildcard domains will not get DNS-01 this pass", slog.String("error", err.Error()))
		return nil
	}
	if !settings.Enabled {
		return nil
	}
	key, err := c.gcdKeys.Resolve(ctx, store.GoogleCloudDNSSecretsKey(), store.GoogleCloudDNSKeyEnvKey)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: resolve google cloud dns key failed, wildcard domains will not get DNS-01 this pass", slog.String("error", err.Error()))
		return nil
	}
	if key == "" {
		return nil
	}
	return ingress.GoogleCloudDNSProvider{Name: "googleclouddns", ServiceAccountJSON: key}
}

// resolveCloudflareDNSProvider returns the Cloudflare DNS-01 provider for
// this reconcile pass, or nil if WithCloudflareDNSTokens was never set,
// the operator hasn't enabled it (store.CloudflareDNSSettings.Enabled),
// or resolving the token fails. Failing to nil rather than returning an
// error keeps a token problem from blocking the whole ingress reconcile:
// it only means wildcard hosts fall back to whatever the non-wildcard
// policy already does with them this pass, exactly as if this feature
// were never configured.
func (c *Controller) resolveCloudflareDNSProvider(ctx context.Context) ingress.DNS01Provider {
	if c.dnsTokens == nil {
		return nil
	}
	dnsSettings, err := c.store.GetCloudflareDNSSettings(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: get cloudflare dns settings failed, wildcard domains will not get DNS-01 this pass", slog.String("error", err.Error()))
		return nil
	}
	if !dnsSettings.Enabled {
		return nil
	}
	token, err := c.dnsTokens.Resolve(ctx, store.CloudflareDNSSecretsKey(), store.CloudflareDNSTokenEnvKey)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: resolve cloudflare dns token failed, wildcard domains will not get DNS-01 this pass", slog.String("error", err.Error()))
		return nil
	}
	if token == "" {
		return nil
	}
	return ingress.CloudflareDNSProvider{Name: "cloudflare", APIToken: token}
}

// resolveRoute53DNSProvider returns the Route53 DNS-01 provider for this
// reconcile pass, or nil if WithRoute53DNSCredentials was never set, the
// operator hasn't enabled it (store.Route53DNSSettings.Enabled), or
// resolving either half of the credential pair fails. Mirrors
// resolveCloudflareDNSProvider's own "fail to nil, never block the whole
// reconcile" shape.
func (c *Controller) resolveRoute53DNSProvider(ctx context.Context) ingress.DNS01Provider {
	if c.route53Creds == nil {
		return nil
	}
	settings, err := c.store.GetRoute53DNSSettings(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: get route53 dns settings failed, wildcard domains will not get DNS-01 this pass", slog.String("error", err.Error()))
		return nil
	}
	if !settings.Enabled {
		return nil
	}
	key := store.Route53DNSSecretsKey()
	accessKeyID, err := c.route53Creds.Resolve(ctx, key, store.Route53DNSAccessKeyIDEnvKey)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: resolve route53 dns access key id failed, wildcard domains will not get DNS-01 this pass", slog.String("error", err.Error()))
		return nil
	}
	secretAccessKey, err := c.route53Creds.Resolve(ctx, key, store.Route53DNSSecretAccessKeyEnvKey)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: resolve route53 dns secret access key failed, wildcard domains will not get DNS-01 this pass", slog.String("error", err.Error()))
		return nil
	}
	if accessKeyID == "" || secretAccessKey == "" {
		return nil
	}
	return ingress.Route53DNSProvider{
		Name:            "route53",
		AccessKeyID:     accessKeyID,
		SecretAccessKey: secretAccessKey,
		Region:          settings.Region,
		HostedZoneID:    settings.HostedZoneID,
	}
}

// dialForService resolves svc's dial address. targetReady gates the
// current desired container on the application controller's Ready
// condition, not just Running+ports (F-002).
func (c *Controller) dialForService(ctx context.Context, svc store.DesiredService, targetReady bool) (string, bool) {
	target := application.ContainerName(svc.Name, application.NameImage(svc), svc.RestartNonce)

	state, inspectErr := c.inspectLocal(ctx, target)
	withheldDial := ""
	if inspectErr != nil {
		c.logger.WarnContext(ctx, "ingress: inspecting service container failed, keeping the last known backend",
			slog.String("service", svc.Name), slog.String("container", target), slog.String("error", inspectErr.Error()))
		if dial, ok := c.lastLocalDial(svc); ok {
			return dial, true
		}
	} else if dial, ok := dialAddr(state, svc.Port); ok && (targetReady || c.passedReadiness(ctx, svc.Name, state)) {
		if !c.nameWithheld(ctx, c.runtime, svc, state) {
			return c.rememberLocalDial(svc, dial), true
		}
		withheldDial = dial
	} else if dial, ok := hostNetworkDial(svc, state, c.hostNetworkOn(ctx)); ok && (targetReady || c.passedReadiness(ctx, svc.Name, state)) {
		return c.rememberLocalDial(svc, dial), true
	}

	prev, err := c.previousReleasesPreferring(ctx, svc.Name, target, warmingImageID(svc, state))
	// Only an unanswered or still running target may keep its saved port; a stopped one freed it.
	if err != nil && (inspectErr != nil || (state != nil && state.Running)) {
		return c.lastLocalDial(svc)
	}
	if err == nil && len(prev) > 0 {
		if dial, ok := dialAddr(&prev[0], svc.Port); ok {
			return c.rememberLocalDial(svc, dial), true
		}
	}
	if withheldDial != "" {
		return c.rememberLocalDial(svc, withheldDial), true
	}
	// The engine answered and nothing serves, so the old port may now be another app's.
	c.remoteDials.forgetLocal(svc.Name)
	c.logger.DebugContext(ctx, "ingress: no ready backend for service, skipping",
		slog.String("service", svc.Name), slog.String("container", target))
	return "", false
}

// nameWithheld reports a rollback target whose network names are still to be
// given back. That reconnect moves its published port, so the serving release
// keeps the traffic until then. A container newer than the last deploy was never held.
func (c *Controller) nameWithheld(ctx context.Context, rt docker.Runtime, svc store.DesiredService, state *docker.ContainerState) bool {
	if attempts, ok := c.deployAttempts(ctx, svc.Name); ok && len(attempts) > 0 && !state.Created.Before(attempts[0].StartedAt) {
		return false
	}
	withheld, err := application.NameWithheld(ctx, rt, svc.AppID, *state)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: reading network names failed", slog.String("service", svc.Name), slog.String("container", state.Name), slog.String("error", err.Error()))
	}
	return withheld
}

// passedReadiness reports whether state is a container that already
// served: it runs a succeeded image and predates the newest deploy
// attempt, so the current deploy did not create it. The Ready condition can
// still belong to a failed retry of an abandoned release right after a
// rollback, and the rollback target must not lose traffic to an older
// release meanwhile. A container the newest deploy just created never
// qualifies, so restarts and same-tag redeploys still wait for Ready.
func (c *Controller) passedReadiness(ctx context.Context, serviceName string, state *docker.ContainerState) bool {
	if state == nil || state.Image == "" || state.Created.IsZero() {
		return false
	}
	attempts, ok := c.deployAttempts(ctx, serviceName)
	if !ok || len(attempts) == 0 || !state.Created.Before(attempts[0].StartedAt) {
		return false
	}
	// A rollback can restart a held container in place: same Created, fresh process.
	if insp, ok := c.runtime.(docker.ExitStateInspector); ok {
		if es, err := insp.InspectExitState(ctx, state.Name); err == nil && es != nil && !es.StartedAt.IsZero() && !es.StartedAt.Before(attempts[0].StartedAt) {
			return false
		}
	}
	for _, a := range attempts {
		if a.Status == store.DeployAttemptStatusSucceeded && docker.SameImageRef(a.Image, state.Image) {
			return true
		}
	}
	return false
}

// streamRoutes builds one ingress.StreamRoute per app stream
// (store.AppStream) whose owning service currently has a running
// container publishing the stream's container port. A stream with no
// such backend yet (mid-deploy, never deployed, or the owning service
// was deleted without its streams being cleaned up) is left out of this
// pass, not a reconcile failure, mirroring dialForService's own "skip,
// pick it up on a later pass" shape for HTTP routes.
func (c *Controller) streamRoutes(ctx context.Context, services []store.DesiredService, gated map[string]store.AppLoginGate) ([]ingress.StreamRoute, error) {
	streams, err := c.store.ListAllAppStreams(ctx)
	if err != nil {
		return nil, err
	}
	if len(streams) == 0 {
		return nil, nil
	}
	byName := make(map[string]*store.DesiredService, len(services))
	for i := range services {
		byName[services[i].Name] = &services[i]
	}
	var routes []ingress.StreamRoute
	for _, s := range streams {
		svc, ok := byName[s.ServiceName]
		if !ok {
			c.logger.WarnContext(ctx, "ingress: app stream targets a service that no longer exists, skipping",
				slog.String("stream_id", s.ID), slog.String("service", s.ServiceName))
			continue
		}
		dial, ok := c.dialForStreamPort(ctx, svc, s.ContainerPort)
		if !ok {
			continue
		}
		// A raw stream onto the HTTP port would skip the sign-in. Port 0 means unknown, so refuse.
		if _, isGated := gated[s.ServiceName]; isGated && (svc.Port == 0 || s.ContainerPort == svc.Port) {
			c.logger.WarnContext(ctx, "ingress: app stream reaches a login gated app's HTTP port, not routed",
				slog.String("stream_id", s.ID), slog.String("service", s.ServiceName))
			continue
		}
		routes = append(routes, ingress.StreamRoute{
			ListenAddr:  ":" + strconv.Itoa(s.HostPort),
			BackendDial: dial,
		})
	}
	return routes, nil
}

// dialForStreamPort resolves svc's currently running container's
// published host port for containerPort specifically, unlike
// dialForService, which only ever reads the service's main (first)
// published port.
func (c *Controller) dialForStreamPort(ctx context.Context, svc *store.DesiredService, containerPort int) (string, bool) {
	target := application.ContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce)
	state, inspectErr := c.runtime.InspectByName(ctx, target)
	if inspectErr != nil {
		c.logger.WarnContext(ctx, "ingress: inspecting service container for a stream failed, keeping the last known backend",
			slog.String("service", svc.Name), slog.String("container", target), slog.String("error", inspectErr.Error()))
		if dial, ok := c.lastStreamDial(*svc, containerPort); ok {
			return dial, true
		}
	} else if dial, ok := streamDial(state, containerPort); ok {
		return c.rememberStreamDial(*svc, containerPort, dial), true
	}
	// Same fallback as HTTP routes: keep the stream on the serving release
	// while the desired one is down or not yet publishing the port.
	prev, err := c.previousReleases(ctx, svc.Name, target)
	if err != nil && (inspectErr != nil || (state != nil && state.Running)) {
		return c.lastStreamDial(*svc, containerPort)
	}
	for _, cs := range prev {
		if dial, ok := streamDial(&cs, containerPort); ok {
			return c.rememberStreamDial(*svc, containerPort, dial), true
		}
	}
	// The engine answered and nothing serves, so the old port may now be another app's.
	c.remoteDials.streams.Delete(streamKey(*svc, containerPort))
	return "", false
}

func streamDial(state *docker.ContainerState, containerPort int) (string, bool) {
	if state == nil || !state.Running {
		return "", false
	}
	for _, p := range state.Ports {
		if p.ContainerPort == containerPort {
			return "127.0.0.1:" + strconv.Itoa(p.HostPort), true
		}
	}
	return "", false
}

func dialAddr(state *docker.ContainerState, port int) (string, bool) {
	if state == nil || !state.Running {
		return "", false
	}
	p, ok := docker.PrimaryPort(state.Ports, port)
	if !ok {
		return "", false
	}
	return "127.0.0.1:" + strconv.Itoa(p.HostPort), true
}

// hostNetworkDial is the backend of a host-network container: it publishes nothing,
// so the app is reached on the loopback at its own port. The setting must be on now and
// the container really on the host network, else a stored grant alone never opens loopback.
func hostNetworkDial(svc store.DesiredService, state *docker.ContainerState, settingOn bool) (string, bool) {
	if state == nil || !state.Running || svc.Port == 0 || !settingOn || !dockerguard.HasHostNetworkGrant(svc.GrantedCaps) {
		return "", false
	}
	if !slices.ContainsFunc(state.Networks, func(n docker.ContainerNetwork) bool { return n.Name == "host" }) {
		return "", false
	}
	return "127.0.0.1:" + strconv.Itoa(svc.Port), true
}

// previousReleases returns serviceName's running, ported containers other
// than exclude, best fallback first: last ready release, then newest.
func (c *Controller) previousReleases(ctx context.Context, serviceName, exclude string) ([]docker.ContainerState, error) {
	return c.previousReleasesPreferring(ctx, serviceName, exclude, "")
}

// previousReleasesPreferring is previousReleases with a held release running
// preferImageID ranked first, so a warming rollback's content keeps serving.
func (c *Controller) previousReleasesPreferring(ctx context.Context, serviceName, exclude, preferImageID string) ([]docker.ContainerState, error) {
	containers, err := c.listLocal(ctx, serviceName+"-")
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: list previous release containers failed",
			slog.String("service", serviceName), slog.String("error", err.Error()))
		return nil, err
	}
	return c.rankReleasesPreferring(ctx, serviceName, exclude, preferImageID, containers), nil
}

// rankReleases filters to fallback candidates and orders them. The
// "name-" prefix also matches sibling services (per-deploy preview
// services), which must never take over the primary route.
func (c *Controller) rankReleases(ctx context.Context, serviceName, exclude string, containers []docker.ContainerState) []docker.ContainerState {
	return c.rankReleasesPreferring(ctx, serviceName, exclude, "", containers)
}

func (c *Controller) rankReleasesPreferring(ctx context.Context, serviceName, exclude, preferImageID string, containers []docker.ContainerState) []docker.ContainerState {
	var out []docker.ContainerState
	for _, cs := range containers {
		if cs.Name == exclude || !cs.Running || len(cs.Ports) == 0 || !application.OwnsContainer(serviceName, cs.Name) {
			continue
		}
		out = append(out, cs)
	}
	if len(out) < 2 {
		return out
	}
	readyRank := c.readyImageRanks(ctx, serviceName)
	excludeRelease := application.ReleaseKey(serviceName, exclude)
	rank := func(cs docker.ContainerState) int {
		r, ready := readyRank[docker.CanonicalImageRef(cs.Image)]
		if !ready || cs.Image == "" {
			return len(readyRank) + 2
		}
		// Same content that already passed readiness, from another release than the warming target.
		if preferImageID != "" && cs.ImageID == preferImageID && application.ReleaseKey(serviceName, cs.Name) != excludeRelease {
			return 0
		}
		return r + 1
	}
	sort.SliceStable(out, func(i, j int) bool {
		if ri, rj := rank(out[i]), rank(out[j]); ri != rj {
			return ri < rj
		}
		if !out[i].Created.Equal(out[j].Created) {
			return out[i].Created.After(out[j].Created)
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// attemptLister is the optional store surface that tells which releases
// passed readiness; stores without it fall back to newest-created.
type attemptLister interface {
	ListDeployAttempts(ctx context.Context, serviceName string) ([]store.DeployAttempt, error)
}

// readyImageRanks maps each succeeded deploy image to its recency rank
// (0 is the latest success).
func (c *Controller) readyImageRanks(ctx context.Context, serviceName string) map[string]int {
	ranks := map[string]int{}
	attempts, ok := c.deployAttempts(ctx, serviceName)
	if !ok {
		return ranks
	}
	for _, a := range attempts {
		if a.Status != store.DeployAttemptStatusSucceeded || a.Image == "" {
			continue
		}
		key := docker.CanonicalImageRef(a.Image)
		if _, seen := ranks[key]; !seen {
			ranks[key] = len(ranks)
		}
	}
	return ranks
}

// applicationReadyByService batches the application controller's Ready
// condition per service, once per pass rather than once per dial.
func (c *Controller) applicationReadyByService(ctx context.Context, services []store.DesiredService) (ready map[string]bool, readyAt map[string]time.Time, err error) {
	names := make([]string, len(services))
	for i, svc := range services {
		names[i] = application.ControllerName(svc.Name)
	}
	conditions, err := c.store.GetConditionsForControllers(ctx, names)
	if err != nil {
		return nil, nil, err
	}
	ready = make(map[string]bool, len(services))
	readyAt = make(map[string]time.Time, len(services))
	for _, svc := range services {
		for _, cond := range conditions[application.ControllerName(svc.Name)] {
			if cond.Type == reconcile.ConditionTypeReady && cond.Status == reconcile.ConditionTrue {
				ready[svc.Name], readyAt[svc.Name] = true, cond.LastTransitionTime
				break
			}
		}
	}
	return ready, readyAt, nil
}

// domainBasicAuthByDomain returns every store.DomainBasicAuth row keyed
// by domain, for routesForService to look up in O(1) per host.
func (c *Controller) domainBasicAuthByDomain(ctx context.Context) (map[string]store.DomainBasicAuth, error) {
	rows, err := c.store.ListDomainBasicAuth(ctx)
	if err != nil {
		return nil, err
	}
	byDomain := make(map[string]store.DomainBasicAuth, len(rows))
	for _, row := range rows {
		byDomain[row.Domain] = row
	}
	return byDomain, nil
}

// domainMaintenanceSet returns the set of domains currently in
// maintenance mode, for the services loop to check per host in O(1),
// mirroring domainBasicAuthByDomain's identical shape for a different
// per-domain toggle.
func (c *Controller) domainMaintenanceSet(ctx context.Context) (map[string]bool, error) {
	domains, err := c.store.ListDomainMaintenance(ctx)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(domains))
	for _, d := range domains {
		set[d] = true
	}
	return set, nil
}

// splitMaintenanceHosts partitions domains into the ones currently in
// maintenance mode and the ones that still need a real backend routed
// to them.
func splitMaintenanceHosts(domains []string, maintenanceByDomain map[string]bool) (maintenance, active []string) {
	for _, host := range domains {
		if maintenanceByDomain[host] {
			maintenance = append(maintenance, host)
		} else {
			active = append(active, host)
		}
	}
	return maintenance, active
}

// domainRedirectByDomain returns every store.DomainRedirect row keyed by
// domain, mirroring domainBasicAuthByDomain's identical shape for a
// different per-domain toggle.
func (c *Controller) domainRedirectByDomain(ctx context.Context) (map[string]store.DomainRedirect, error) {
	rows, err := c.store.ListDomainRedirects(ctx)
	if err != nil {
		return nil, err
	}
	byDomain := make(map[string]store.DomainRedirect, len(rows))
	for _, row := range rows {
		byDomain[row.Domain] = row
	}
	return byDomain, nil
}

// excludeRedirectedHosts returns the subset of hosts with no entry in
// redirectByDomain: the hosts that still need a real backend dialed,
// after maintenance and redirect hosts have both been carved out.
func excludeRedirectedHosts(hosts []string, redirectByDomain map[string]store.DomainRedirect) []string {
	var out []string
	for _, host := range hosts {
		if _, redirected := redirectByDomain[host]; !redirected {
			out = append(out, host)
		}
	}
	return out
}

// routesForService builds one ProxyRoute per entry in hosts that has
// basic auth and/or WAF/rate-limit configured (each needs its own Handle
// chain, since Caddy has no notion of "this host within a shared route
// is exempt"), plus one shared ProxyRoute carrying every host that has
// neither. A service with no customized domains reproduces this
// controller's behavior before either feature existed exactly: a single
// route with every host. hosts is the caller's already-filtered subset
// of the service's own domains (Reconcile excludes any domain in
// maintenance mode before calling this), not necessarily svc.Domains
// verbatim.
func (c *Controller) routesForService(ctx context.Context, hosts []string, dial string, authByDomain map[string]store.DomainBasicAuth, wafByDomain map[string]store.DomainWAF, errorPagesByDomain map[string][]store.DomainErrorPage, hiddenByDomain map[string]bool) []ingress.ProxyRoute {
	var open []string
	var routes []ingress.ProxyRoute
	for _, host := range hosts {
		var account *ingress.BasicAuthAccount
		if auth, protected := authByDomain[host]; protected {
			resolved, ok := c.resolveBasicAuthAccount(ctx, host, auth)
			if !ok {
				// A domain configured for basic auth that this pass cannot
				// resolve a password for (no resolver wired, or the secret
				// itself failed to resolve) is left unrouted this pass
				// rather than served unprotected: failing a security
				// control closed is worse to leave silent than a domain
				// being briefly unreachable, unlike dialForService's own
				// "no backend yet" cases above, which fail open to "just
				// not routed yet."
				continue
			}
			account = resolved
		}

		waf := domainWAFConfig(wafByDomain[host])
		errorPages := domainErrorPagesConfig(errorPagesByDomain[host])
		if account == nil && waf == nil && len(errorPages) == 0 && !hiddenByDomain[host] {
			open = append(open, host)
			continue
		}
		routes = append(routes, ingress.ProxyRoute{Hosts: []string{host}, BackendDial: dial, BasicAuth: account, WAF: waf, ErrorPages: errorPages, Hidden: hiddenByDomain[host]})
	}
	if len(open) > 0 {
		routes = append(routes, ingress.ProxyRoute{Hosts: open, BackendDial: dial})
	}
	return routes
}

// domainWAFConfig converts row into an ingress.WAFConfig, or nil when
// row has neither the WAF nor rate limiting turned on: the zero value of
// store.DomainWAF (what wafByDomain[host] returns for any host with no
// row at all) always takes this nil branch, reproducing this
// controller's behavior before this feature existed exactly.
func domainWAFConfig(row store.DomainWAF) *ingress.WAFConfig {
	if !row.WAFEnabled && row.RateLimitRPS <= 0 {
		return nil
	}
	return &ingress.WAFConfig{
		Enabled:        row.WAFEnabled,
		Blocking:       row.WAFMode == store.DomainWAFModeBlock,
		RateLimitRPS:   row.RateLimitRPS,
		RateLimitBurst: row.RateLimitBurst,

		ExcludedRuleIDs: row.ExcludedRuleIDs,
	}
}

// domainWAFByDomain returns every store.DomainWAF row keyed by domain,
// mirroring domainBasicAuthByDomain's identical shape for a different
// per-domain toggle.
func (c *Controller) domainWAFByDomain(ctx context.Context) (map[string]store.DomainWAF, error) {
	rows, err := c.store.ListDomainWAF(ctx)
	if err != nil {
		return nil, err
	}
	byDomain := make(map[string]store.DomainWAF, len(rows))
	for _, row := range rows {
		byDomain[row.Domain] = row
	}
	return byDomain, nil
}

// domainErrorPagesConfig converts rows into []ingress.ErrorPage, or nil
// when rows is empty: the zero value of errorPagesByDomain[host] (what
// any host with no configured error pages gets) always takes this nil
// branch, reproducing this controller's behavior before this feature
// existed exactly.
func domainErrorPagesConfig(rows []store.DomainErrorPage) []ingress.ErrorPage {
	if len(rows) == 0 {
		return nil
	}
	pages := make([]ingress.ErrorPage, len(rows))
	for i, row := range rows {
		pages[i] = ingress.ErrorPage{StatusCode: row.StatusCode, Body: row.Body}
	}
	return pages
}

// domainErrorPagesByDomain returns every store.DomainErrorPage row
// grouped by domain, mirroring domainWAFByDomain's shape for a
// per-domain collection instead of a single row.
func (c *Controller) domainErrorPagesByDomain(ctx context.Context) (map[string][]store.DomainErrorPage, error) {
	rows, err := c.store.ListAllDomainErrorPages(ctx)
	if err != nil {
		return nil, err
	}
	byDomain := make(map[string][]store.DomainErrorPage, len(rows))
	for _, row := range rows {
		byDomain[row.Domain] = append(byDomain[row.Domain], row)
	}
	return byDomain, nil
}

// resolveBasicAuthAccount reads domain's password fresh every call and
// returns it bcrypt hashed, reusing the hash while the password is unchanged.
func (c *Controller) resolveBasicAuthAccount(ctx context.Context, domain string, auth store.DomainBasicAuth) (*ingress.BasicAuthAccount, bool) {
	const dropMsg = "basic auth password could not be read or hashed, so the domain is not routed rather than served unprotected: set the password again"
	if c.basicAuthSecrets == nil {
		c.issues.note(domain, store.DomainCondBasicAuthUnresolved, store.DomainConditionDropped, "basic auth is configured but no master key is set, so the domain is not routed rather than served unprotected")
		return nil, false
	}
	secretService, secretKey := store.DomainBasicAuthSecretsKey(domain), store.DomainBasicAuthPasswordEnvKey
	if app, ok := c.previewFallbackGates[domain]; ok {
		secretService, secretKey = store.PreviewGateSecretsKey(app), store.PreviewGatePasswordEnvKey
	}
	password, err := c.basicAuthSecrets.Resolve(ctx, secretService, secretKey)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: resolve domain basic auth password failed, domain will not be routed this pass",
			slog.String("domain", domain), slog.String("error", err.Error()))
		c.issues.note(domain, store.DomainCondBasicAuthUnresolved, store.DomainConditionDropped, dropMsg)
		return nil, false
	}
	hash, err := c.basicAuthHashes.hashFor(domain, password)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: hash domain basic auth password failed, domain will not be routed this pass",
			slog.String("domain", domain), slog.String("error", err.Error()))
		c.issues.note(domain, store.DomainCondBasicAuthUnresolved, store.DomainConditionDropped, dropMsg)
		return nil, false
	}
	return &ingress.BasicAuthAccount{Username: auth.Username, Password: hash}, true
}

// domainTLSCertOverrides resolves every store.DomainTLSCert row into an
// ingress.TLSCertificateOverride, fresh every call: this controller
// never persists decrypted certificate material across reconcile
// passes. A domain whose certificate or key this pass cannot resolve (no
// resolver wired, or the secret itself
// failed to resolve) is simply omitted, not an error: see
// WithDomainTLSCertSecrets's doc comment for why that's a fail-open
// choice here, unlike basic auth's fail-closed one.
func (c *Controller) domainTLSCertOverrides(ctx context.Context) ([]ingress.TLSCertificateOverride, error) {
	rows, err := c.store.ListDomainTLSCerts(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	if c.tlsCertSecrets == nil {
		for _, row := range rows {
			c.issues.note(row.Domain, store.DomainCondCustomCertUnresolved, store.DomainConditionDegraded,
				"a custom certificate is uploaded but no master key is set, so automatic issuance is used instead")
		}
		return nil, nil
	}

	const customCertMsg = "the uploaded certificate or key could not be read, so automatic issuance is used instead: upload the certificate again"
	overrides := make([]ingress.TLSCertificateOverride, 0, len(rows))
	for _, row := range rows {
		key := store.DomainTLSCertSecretsKey(row.Domain)
		certPEM, err := c.tlsCertSecrets.Resolve(ctx, key, store.DomainTLSCertCertificateEnvKey)
		if err != nil {
			c.logger.WarnContext(ctx, "ingress: resolve domain tls certificate failed, domain falls back to automatic issuance this pass",
				slog.String("domain", row.Domain), slog.String("error", err.Error()))
			c.issues.note(row.Domain, store.DomainCondCustomCertUnresolved, store.DomainConditionDegraded, customCertMsg)
			continue
		}
		keyPEM, err := c.tlsCertSecrets.Resolve(ctx, key, store.DomainTLSCertPrivateKeyEnvKey)
		if err != nil {
			c.logger.WarnContext(ctx, "ingress: resolve domain tls private key failed, domain falls back to automatic issuance this pass",
				slog.String("domain", row.Domain), slog.String("error", err.Error()))
			c.issues.note(row.Domain, store.DomainCondCustomCertUnresolved, store.DomainConditionDegraded, customCertMsg)
			continue
		}
		overrides = append(overrides, ingress.TLSCertificateOverride{Host: row.Domain, CertPEM: certPEM, KeyPEM: keyPEM})
	}
	return overrides, nil
}

// publishCustomCerts mirrors the public chain of each served upload into cert
// storage, so status reads report it instead of the automatic certificate.
func (c *Controller) publishCustomCerts(ctx context.Context, overrides []ingress.TLSCertificateOverride) {
	if c.certStore == nil {
		return
	}
	warn := func(err error) {
		c.logger.WarnContext(ctx, "ingress: publish custom certificate status failed", slog.String("error", err.Error()))
	}
	keep := make(map[string]bool, len(overrides))
	for _, o := range overrides {
		key := alerting.CustomCertStorageKey(o.Host)
		keep[key] = true
		chain := publicChain(o.CertPEM)
		if v, err := c.certStore.GetCertStorageValue(ctx, key); err == nil && bytes.Equal(v.Value, chain) {
			continue
		}
		if err := c.certStore.SaveCertStorageValue(ctx, key, chain); err != nil {
			warn(err)
		}
	}
	keys, err := c.certStore.ListCertStorageKeys(ctx, alerting.CustomCertStoragePrefix, true)
	if err != nil {
		warn(err)
		return
	}
	for _, key := range keys {
		if !keep[key] {
			if err := c.certStore.DeleteCertStorageValue(ctx, key); err != nil {
				warn(err)
			}
		}
	}
}

// publicChain keeps only CERTIFICATE blocks, so a key pasted with the chain is never copied.
func publicChain(certPEM string) []byte {
	var out []byte
	for block, rest := pem.Decode([]byte(certPEM)); block != nil; block, rest = pem.Decode(rest) {
		if block.Type == "CERTIFICATE" {
			out = append(out, pem.EncodeToMemory(block)...)
		}
	}
	return out
}

func notReady(reason string, err error) reconcile.Result {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: reason, Message: msg,
	}}}
}

func fallbackLifetimeString(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	return d.String()
}

// splitDerivedServices marks services named "<other service>-<suffix>"
// (per-deploy preview services) and collects the hosts every other service
// is configured for.
func splitDerivedServices(services []store.DesiredService, sets map[string]map[string][]string) (derived map[string]bool, primaryHosts map[string]bool) {
	names := make(map[string]bool, len(services))
	for _, svc := range services {
		names[svc.Name] = true
	}
	derived = map[string]bool{}
	primaryHosts = map[string]bool{}
	for _, svc := range services {
		for i := len(svc.Name) - 1; i > 0; i-- {
			if svc.Name[i] == '-' && names[svc.Name[:i]] {
				derived[svc.Name] = true
				break
			}
		}
	}
	for _, svc := range services {
		if derived[svc.Name] {
			continue
		}
		for _, h := range routedDomains(svc, sets) {
			primaryHosts[h] = true
		}
	}
	return derived, primaryHosts
}

func withoutHosts(hosts []string, drop map[string]bool) []string {
	var out []string
	for _, h := range hosts {
		if !drop[h] {
			out = append(out, h)
		}
	}
	return out
}

// staticRoutesFor splits a site's hosts so each gated host gets its own
// route with basic auth; a gated host whose account cannot be resolved is
// dropped (fail closed) rather than served publicly.
func (c *Controller) staticRoutesFor(ctx context.Context, site store.StaticSite, rules *staticroutes.Ruleset, authByDomain map[string]store.DomainBasicAuth, siteGate *ingress.BasicAuthAccount, proxies []ingress.StaticProxy) []ingress.StaticRoute {
	var open []string
	var routes []ingress.StaticRoute
	for _, host := range site.Domains {
		auth, gated := authByDomain[host]
		if !gated {
			open = append(open, host)
			continue
		}
		account, ok := c.resolveBasicAuthAccount(ctx, host, auth)
		if !ok {
			continue
		}
		routes = append(routes, ingress.StaticRoute{Hosts: []string{host}, RootDir: site.RootDir, Rules: rules, BasicAuth: account})
	}
	if len(open) > 0 {
		routes = append([]ingress.StaticRoute{{Hosts: open, RootDir: site.RootDir, Rules: rules, BasicAuth: siteGate}}, routes...)
	}
	for i := range routes {
		routes[i].Proxies = proxies
	}
	if c.dashboardDial != "" {
		for i := range routes {
			routes[i].FormsDial, routes[i].FormsApp, routes[i].FormsHeaders = c.dashboardDial, site.Name, controlPlaneHopHeaders()
		}
	}
	return routes
}

// staticSiteGateUser is the fixed username of a site's shared password gate.
const staticSiteGateUser = "site"

// staticSiteGateStore is implemented by *store.DB; a store without it means no site is gated.
type staticSiteGateStore interface {
	ListStaticSitePasswordHashes(ctx context.Context) (map[string]string, error)
}

// staticSiteGates maps site name to its basic auth account; the stored value is already a bcrypt hash.
func (c *Controller) staticSiteGates(ctx context.Context) (map[string]*ingress.BasicAuthAccount, error) {
	gs, ok := c.store.(staticSiteGateStore)
	if !ok {
		return nil, nil
	}
	hashes, err := gs.ListStaticSitePasswordHashes(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*ingress.BasicAuthAccount, len(hashes))
	for name, h := range hashes {
		out[name] = &ingress.BasicAuthAccount{Username: staticSiteGateUser, Password: h}
	}
	return out, nil
}

// deployGate picks the account guarding a site's per-deploy hosts: the site
// password, else the first gated domain's credential. false means a gated
// domain could not be resolved, so no deploy host is served (fail closed).
func (c *Controller) deployGate(ctx context.Context, site store.StaticSite, authByDomain map[string]store.DomainBasicAuth, siteGate *ingress.BasicAuthAccount) (*ingress.BasicAuthAccount, bool) {
	if siteGate != nil {
		return siteGate, true
	}
	for _, d := range site.Domains {
		if auth, gated := authByDomain[d]; gated {
			return c.resolveBasicAuthAccount(ctx, d, auth)
		}
	}
	return nil, true
}

type upstreamTLSReader interface {
	GetFixitSetting(ctx context.Context, key string) (string, bool, error)
}

// WithTunnelRoutes reports the hostnames an enabled tunnel currently routes to this server.
func WithTunnelRoutes(fn func(context.Context) []string) Option {
	return func(c *Controller) { c.tunnelRoutes = fn }
}

// publishedTunnelHosts are app hostnames published through our own connector, which gets an internal certificate.
func (c *Controller) publishedTunnelHosts(ctx context.Context, services []store.DesiredService) []string {
	st, ok := c.store.(upstreamTLSReader)
	if !ok {
		return nil
	}
	raw, found, err := st.GetFixitSetting(ctx, store.TunnelPublishedSettingKey)
	if err != nil || !found || raw == "" {
		if err != nil {
			c.logger.WarnContext(ctx, "ingress: read published tunnel hosts", slog.String("error", err.Error()))
		}
		return nil
	}
	var entries []store.TunnelPublished
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		c.logger.WarnContext(ctx, "ingress: decode published tunnel hosts", slog.String("error", err.Error()))
		return nil
	}
	var hosts []string
	for _, e := range entries {
		// A domain moved or removed since publishing must get its normal certificate again.
		owns := slices.ContainsFunc(services, func(s store.DesiredService) bool {
			return s.Name == e.AppID && slices.ContainsFunc(s.Domains, func(d string) bool { return strings.EqualFold(d, e.Hostname) })
		})
		if e.InternalCert && owns {
			hosts = append(hosts, e.Hostname)
		}
	}
	return hosts
}

// upstreamTLSHosts is the primary domain when applied as terminated upstream and the tunnel still routes it.
func (c *Controller) upstreamTLSHosts(ctx context.Context, primary string) []string {
	st, ok := c.store.(upstreamTLSReader)
	if !ok || primary == "" || c.tunnelRoutes == nil {
		return nil
	}
	host, found, err := st.GetFixitSetting(ctx, store.UpstreamTLSHostSettingKey)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: read upstream tls host", slog.String("error", err.Error()))
		return nil
	}
	if !found || !strings.EqualFold(host, primary) || !slices.Contains(c.tunnelRoutes(ctx), strings.ToLower(primary)) {
		return nil
	}
	return []string{primary}
}
