// spec: f245d993bf94

package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/glincker/levelrail/internal/version"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/dbadvisor/migrationlint"
	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/reconcile/objectstorage"
	"github.com/glincker/levelrail/internal/runtimesettings"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/appsleep"
	"github.com/glincker/levelrail/internal/canary"
	"github.com/glincker/levelrail/internal/dbprovision"
	"github.com/glincker/levelrail/internal/deployurls"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/domainreach"
	"github.com/glincker/levelrail/internal/experimental"
	ingressdriver "github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/janitor"
	"github.com/glincker/levelrail/internal/loadbalancer"
	"github.com/glincker/levelrail/internal/models"
	"github.com/glincker/levelrail/internal/napmem"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/privnet"
	"github.com/glincker/levelrail/internal/proxyroutes"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/reconcile/cloudflaretunnel"
	"github.com/glincker/levelrail/internal/reconcile/database"
	exposurereconcile "github.com/glincker/levelrail/internal/reconcile/exposure"
	firewallreconcile "github.com/glincker/levelrail/internal/reconcile/firewall"
	ingressreconcile "github.com/glincker/levelrail/internal/reconcile/ingress"
	meshreconcile "github.com/glincker/levelrail/internal/reconcile/mesh"
	"github.com/glincker/levelrail/internal/reconcile/nodehealth"
	proxyroutesreconcile "github.com/glincker/levelrail/internal/reconcile/proxyroutes"
	registryreconcile "github.com/glincker/levelrail/internal/reconcile/registry"
	"github.com/glincker/levelrail/internal/reconcile/tailscale"
	"github.com/glincker/levelrail/internal/secretprovider"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/sharedenv"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tailnet"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/internal/vault"
	"github.com/glincker/levelrail/kit/firewall"
	"github.com/glincker/levelrail/kit/probe"
)

// Re-lists desired state on every call, so it is level-triggered by construction.
// The ingress controller stays on the local runtime: Caddy is embedded here and cannot reach a remote container.
type dynamicSourceDeps struct {
	deployGate         deployGate
	previewNotifier    previewNotifier
	db                 *store.DB
	onboardingReports  *agent.OnboardingStore
	runtime            docker.Runtime
	driver             *ingressdriver.Driver
	logger             *slog.Logger
	telemetryDB        *telemetry.DB
	secretsManager     *secrets.Manager
	agentRegistry      *agent.Registry
	heartbeatTimeout   time.Duration
	meshCfg            *meshSetup
	meshDNSAddr        string
	dashboardDial      string
	gateSecret         string
	routeCheck         ingressdriver.RouteCheck
	networkPrefix      string
	firewallRulePrefix string
	// databaseSlowQueryThresholdMs is 0 (databaseSlowQueryThresholdMs's own
	// "use the default" signal) unless APP_DATABASE_SLOW_QUERY_THRESHOLD_MS
	// is set; see database.WithSlowQueryThreshold.
	databaseSlowQueryThresholdMs int
	// Lets two instances on one Docker daemon tell their own resources from each other's stale leftovers.
	instanceID string
	// livenessTracker outlives the per-pass controllers below, which is
	// the whole point: see application.WithLivenessTracker.
	livenessTracker *application.LivenessTracker
	imageIDs        *application.ImageIDCache
	// snapNodes outlives each pass so a run from one pass invalidates the next pass's listings.
	snapNodes *application.SnapshotNodes
	// restartBackoff is shared for the same reason as livenessTracker.
	restartBackoff *application.RestartBackoff
	// handoffBackoff is shared too, or a broken release would repeat its outage every pass.
	handoffBackoff *application.HandoffBackoff
	// retainedDeploys outlives the per-pass controllers so its failure counts survive them.
	retainedDeploys *deployurls.Guard
	// publicHost is APP_PUBLIC_HOST, threaded to the ingress controller
	// for the zero-config fallback domain feature; see
	// ingressreconcile.WithPublicHost's own doc comment.
	publicHost string
	// livePublicHosts reads the server address each pass, plus the earlier ones still routed.
	livePublicHosts func(context.Context) (string, []string)
	// appPublicURL is the address LEVELRAIL_APP_URL carries; nil leaves it unset.
	appPublicURL func(ctx context.Context, service string) string
	// Lets a second instance on the same host run its ingress on other ports.
	ingressHTTPSAddr string
	ingressHTTPAddr  string
	// httpRedirect is httpRedirectEnabled: Caddy serves port 80 and redirects to https.
	httpRedirect bool
	models       *modelDeps
	// orphanReaper removes leftover containers and volumes on a schedule.
	orphanReaper *orphans.Reaper
	// janitor runs scheduled cleanup passes on the local node.
	janitor     *janitor.Engine
	ingressEdge ingressEdge
	// agentTunnels is nil unless the agent-ingress-tunnel flag was on at boot.
	agentTunnels *ingressreconcile.AgentTunnels
	// runtimeSettings is read each pass so a saved ingress body cap lands without a restart.
	runtimeSettings func() *runtimesettings.Service
	// lbRegistry is shared with the API so it can report live upstream status.
	lbRegistry *loadbalancer.Registry
	// proxySyncer is shared with the API so passes on one directory serialise.
	proxySyncer *proxyroutes.Syncer
	// dns01AllHosts reads the live DNS-01-for-every-host setting.
	dns01AllHosts func(context.Context) bool
	// dns01BehindNAT and dns01Zone let ingress detection pick DNS-01; nil means off.
	dns01BehindNAT func(context.Context) bool
	dns01Zone      func(ctx context.Context, provider, host string) domainreach.Zone
	// dns01HubToken reads the Cloudflare hub token for DNS-01; nil without a master key.
	dns01HubToken func(context.Context) (string, error)
	// dns01HubTokenFor reads the token of the account that holds a host's zone.
	dns01HubTokenFor func(context.Context, string) (string, error)
	// stableSleepRoutes reads the live stable sleep routes setting.
	stableSleepRoutes func(context.Context) bool
	// staleRouteMaxAge reads the live limit on reusing a slow node's address.
	staleRouteMaxAge func() time.Duration
	// previewWildcard reads the live previews.domain and whether its wildcard record is confirmed.
	previewWildcard func(context.Context) ingressreconcile.PreviewWildcardState
	// previewGateRequired lists the preview services that must be gated before they are routed.
	previewGateRequired func(context.Context) ([]string, error)
	// lanDomain reads the live ingress.lan_domain setting.
	lanDomain func(context.Context) string
	// internalSuffixes reads the live ingress.internal_suffixes list.
	internalSuffixes func(context.Context) []string
	// fallbackCerts reads the live ingress.fallback_certs mode.
	fallbackCerts func(context.Context) string
	// issueWildcardDNS reads the live ingress.issue_for_wildcard_dns_hosts setting.
	issueWildcardDNS func(context.Context) bool
	// deployWindows reads the live drain, stable, watch and hold timings.
	deployWindows func(context.Context) deploysafety.Windows
	// restartPolicy reads the live container restart policy setting.
	restartPolicy func(context.Context) string
	// elevatedCaps reads the live elevated template capability setting.
	elevatedCaps func(context.Context) bool
	// hostNetworkGrant and devicesGrant read the live host grant settings.
	hostNetworkGrant func(context.Context) bool
	devicesGrant     func(context.Context) bool
	// dockerAPI is nil when no daemon socket could be resolved at boot.
	dockerAPI application.DockerAPISockets
	// workloadIdentity is the app token directory source, always wired.
	workloadIdentity application.WorkloadIdentityMounts
	// dependsOnTimeout reads the live compose depends_on wait limit.
	dependsOnTimeout func(context.Context) time.Duration
	// startAfterTimeout reads the live start-after wait limit.
	startAfterTimeout func(context.Context) time.Duration
	// spreadPlan picks replica nodes for apps under placement.replica_spread; nil keeps every replica home.
	spreadPlan spreadPlanner
	// spreadNodes outlives each pass so a hung node never gets a second call for the same app.
	spreadNodes *application.SpreadNodeState
	// lanes runs each remote node's apps apart, so a hung node holds only its own.
	lanes *reconcile.Lanes
}

func dynamicSource(deps dynamicSourceDeps) reconcile.Source {
	remoteDials := ingressreconcile.NewRemoteDials(deps.staleRouteMaxAge)
	ingressPass := ingressreconcile.NewPassMemory()
	return func(ctx context.Context) ([]reconcile.Controller, error) {
		services, err := deps.db.ListDesiredServices(ctx)
		if err != nil {
			return nil, fmt.Errorf("list desired services: %w", err)
		}
		databases, err := deps.db.ListDesiredDatabases(ctx)
		if err != nil {
			return nil, fmt.Errorf("list desired databases: %w", err)
		}
		nodes, err := deps.db.ListNodes(ctx)
		if err != nil {
			return nil, fmt.Errorf("list nodes: %w", err)
		}
		modelRows, err := deps.db.ListModels(ctx)
		if err != nil {
			return nil, fmt.Errorf("list models: %w", err)
		}

		controllers := make([]reconcile.Controller, 0, len(services)+len(databases)+len(nodes)+2)
		controllers = append(controllers, withServiceRevisions(appControllersFor(ctx, deps, services), services)...)
		controllers = append(controllers, withDatabaseRevisions(databaseControllersFor(ctx, deps, databases), databases)...)
		controllers = append(controllers, databaseCopyControllersFor(ctx, deps, databases)...)
		controllers = append(controllers, withModelRevisions(modelControllersFor(deps, modelRows), modelRows)...)
		for _, n := range nodes {
			controllers = append(controllers, nodehealth.New(n.ID, deps.db, deps.heartbeatTimeout, nodehealth.WithPendingExpiry(nodePendingExpireAfter()), nodehealth.WithSlowness(nodeSlowness(deps.agentRegistry))))
		}

		ingressOpts := []ingressreconcile.Option{
			ingressreconcile.WithLogger(deps.logger),
			ingressreconcile.WithPublicHost(deps.publicHost),
			ingressreconcile.WithLivePublicHost(deps.livePublicHosts),
			ingressreconcile.WithCertStore(deps.db),
			ingressreconcile.WithServedHostsRecorder(deps.db),
			ingressreconcile.WithDomainConditionsRecorder(deps.db),
			ingressreconcile.WithDNS01HostLister(deps.db),
			ingressreconcile.WithAuditRecorder(deps.db),
			ingressreconcile.WithListenAddr(deps.ingressHTTPSAddr),
			ingressreconcile.WithHostNetworkGrant(deps.hostNetworkGrant),
			ingressreconcile.WithHTTPListenAddr(deps.ingressHTTPAddr),
			ingressreconcile.WithAdminListen(ingressAdminListen()),
			ingressreconcile.WithHTTPRedirect(deps.httpRedirect),
			ingressreconcile.WithRequestStats(),
			ingressreconcile.WithFirewall(),
			ingressreconcile.WithRouteCheck(deps.routeCheck),
			// Lets Reconcile flag a service placed on an unreachable node.
			ingressreconcile.WithLocalNodeID(localNodeIDOf(deps)),
			// Routes remote apps to their node's mesh address.
			ingressreconcile.WithMeshPaths(newMeshPathResolver(deps.meshCfg, deps.db)),
		}
		if deps.agentTunnels != nil {
			ingressOpts = append(ingressOpts, ingressreconcile.WithAgentTunnels(deps.agentTunnels))
		}
		ingressOpts = append(ingressOpts, deps.ingressEdge.options(ctx, deps.db, deps.logger, deps.settingsService())...)
		if experimental.Enabled(experimental.AIModels) {
			ingressOpts = append(ingressOpts, ingressreconcile.WithModelHosts(models.HostLister{Store: deps.db, Hosts: deps.models.hosts}))
		}
		_, skewIngress := nextSkewOptions(ctx, deps.db, deps.logger)
		ingressOpts = append(ingressOpts, skewIngress, ingressreconcile.WithDomainLimitCeilings(func(ctx context.Context) (int64, int) {
			s := deps.settingsService()
			return int64(s.Limit(ctx, runtimesettings.KeyDomainLimitsMaxBodyBytes)), s.Limit(ctx, runtimesettings.KeyDomainLimitsMaxTimeoutSeconds)
		}), ingressreconcile.WithDomainTuningBounds(func(ctx context.Context) ingressreconcile.TuningBounds {
			s := deps.settingsService()
			return ingressreconcile.TuningBounds{
				MinSeconds: s.Limit(ctx, runtimesettings.KeyDomainTuningMinTimeoutSeconds), MaxSeconds: s.Limit(ctx, runtimesettings.KeyDomainTuningMaxTimeoutSeconds),
				MaxStreamSeconds: s.Limit(ctx, runtimesettings.KeyDomainTuningMaxStreamSeconds),
			}
		}))
		if deps.dashboardDial != "" {
			ingressOpts = append(ingressOpts, ingressreconcile.WithDashboardDial(deps.dashboardDial), ingressreconcile.WithGateSecret(deps.gateSecret))
		}
		tunnelRoutes := &cloudflaretunnel.RouteReader{}
		ingressOpts = append(ingressOpts, ingressreconcile.WithTunnelRoutes(func(ctx context.Context) []string {
			return tunnelRoutes.Hostnames(ctx, deps.db, deps.runtime, deps.networkPrefix)
		}))
		ingressOpts = append(ingressOpts, ingressreconcile.WithStandaloneControlPorts(standaloneSafety().ControlPorts))
		// Cloudflare DNS-01 for wildcard domains: same nil-secretsManager
		// hazard as the Tunnel token below, and the same "skipped
		// entirely without a master key" fallback.
		if deps.secretsManager != nil {
			ingressOpts = append(ingressOpts, ingressreconcile.WithCloudflareDNSTokens(deps.secretsManager))
			// Prefers Cloudflare if both DNS-01 providers are enabled.
			ingressOpts = append(ingressOpts, ingressreconcile.WithRoute53DNSCredentials(deps.secretsManager))
			ingressOpts = append(ingressOpts, ingressreconcile.WithGoogleCloudDNSKey(deps.secretsManager), ingressreconcile.WithDNSTokens(deps.secretsManager))
			// Per-domain HTTP Basic Auth passwords: same nil-secretsManager
			// hazard as Cloudflare DNS-01 above, same "no domain gets a
			// basic_auth handler" fallback when absent.
			ingressOpts = append(ingressOpts, ingressreconcile.WithDomainBasicAuthSecrets(deps.secretsManager))
			// BYO TLS certificate uploads: same nil-secretsManager hazard
			// as basic auth above, same "domain falls back to automatic
			// issuance" fallback when absent.
			ingressOpts = append(ingressOpts, ingressreconcile.WithDomainTLSCertSecrets(deps.secretsManager))
		}
		// Unconditional: the dial target is a fixed loopback address, not a secret.
		ingressOpts = append(ingressOpts, ingressreconcile.WithRegistryDial(registryDialAddr()), ingressreconcile.WithRemoteDials(remoteDials), ingressreconcile.WithPassMemory(ingressPass))
		ingressOpts = append(ingressOpts,
			ingressreconcile.WithImplicitLoadBalancing(implicitLoadBalancing(deps.logger)),
			ingressreconcile.WithNodeUpstreams(lbNodeUpstreams{db: deps.db, local: deps.runtime, registry: deps.agentRegistry, localNodeID: localNodeIDOf(deps)}),
		)
		if experimental.Enabled(experimental.LoadBalancer) {
			ingressOpts = append(ingressOpts, ingressreconcile.WithLoadBalancers(deps.db, deps.lbRegistry))
		}
		ingressOpts = append(ingressOpts, ingressreconcile.WithAppWake(deps.db, dashboardDialAddr(httpAddr()), appWakeToken()), ingressreconcile.WithSleepGate(appsleep.Routes))
		ingressOpts = append(ingressOpts, ingressreconcile.WithCanaries(deps.db), ingressreconcile.WithCanaryDials(canary.DefaultDials()))
		ingressOpts = append(ingressOpts, ingressreconcile.WithDNS01AllHosts(deps.dns01AllHosts), ingressreconcile.WithStableSleepRoutes(deps.stableSleepRoutes), deployHoldRouteOption(deps.settingsService), ingressreconcile.WithPreviewWildcard(deps.previewWildcard), ingressreconcile.WithPreviewGateRequired(deps.previewGateRequired), ingressreconcile.WithLANDomain(deps.lanDomain), ingressreconcile.WithFallbackCerts(deps.fallbackCerts), ingressreconcile.WithInternalSuffixes(deps.internalSuffixes), ingressreconcile.WithIssueForWildcardDNSHosts(deps.issueWildcardDNS))
		ingressOpts = append(ingressOpts, ingressreconcile.WithTLSLibrarySettings(deps.tlsLibrarySettings), previewNoindexOption(deps.settingsService))
		ingressOpts = append(ingressOpts, ingressreconcile.WithAutoDNS01(deps.dns01BehindNAT, deps.dns01Zone), ingressreconcile.WithHubDNSToken(deps.dns01HubToken), ingressreconcile.WithHubDNSTokenFor(deps.dns01HubTokenFor), delegationLimitsOption(deps.settingsService))
		controllers = append(controllers, ingressreconcile.New(deps.db, deps.runtime, deps.driver, ingressOpts...))
		if deps.proxySyncer != nil {
			controllers = append(controllers, proxyroutesreconcile.New(deps.proxySyncer))
		}

		// Local runtime unconditionally, same reasoning as the ingress
		// controller above: per-app networks are single-node scope until
		// the WireGuard mesh exists.
		gcMax := func(ctx context.Context) int {
			if s := deps.settingsService(); s != nil {
				return s.Int(ctx, runtimesettings.KeyNetworkGCMaxRemovals)
			}
			return 0
		}
		controllers = append(controllers, application.NewNetworkCleanupController(deps.db, deps.runtime, deps.networkPrefix, deps.instanceID).WithMaxRemovals(gcMax).WithHold(deps.orphanReaper.Held))
		for _, n := range nodes {
			if runtimeNodeID(deps, n.ID) == "" {
				continue
			}
			if nodeRuntime, err := resolveNodeTransport(deps.runtime, deps.agentRegistry, n.ID); err == nil {
				controllers = append(controllers, application.NewNetworkCleanupController(deps.db, nodeRuntime, deps.networkPrefix, deps.instanceID).ForNode(n.ID).WithMaxRemovals(gcMax).WithHold(deps.orphanReaper.Held))
			}
		}
		controllers = append(controllers, privnet.NewController(deps.db, deps.runtime, deps.networkPrefix, deps.instanceID).WithHold(deps.orphanReaper.Held))
		for _, n := range nodes {
			if runtimeNodeID(deps, n.ID) == "" {
				continue
			}
			if nodeRuntime, err := resolveNodeTransport(deps.runtime, deps.agentRegistry, n.ID); err == nil {
				controllers = append(controllers, privnet.NewController(deps.db, nodeRuntime, deps.networkPrefix, deps.instanceID).ForNode(n.ID).WithHold(deps.orphanReaper.Held))
			}
		}
		if deps.orphanReaper != nil {
			controllers = append(controllers, orphans.NewController(deps.orphanReaper))
		}
		if deps.janitor != nil {
			controllers = append(controllers, janitor.NewController(deps.janitor))
		}

		// Platform-wide singleton on the local runtime; a nil secretsManager is handled inside cloudflaretunnel.New.
		var tunnelTokens cloudflaretunnel.TokenResolver
		if deps.secretsManager != nil {
			tunnelTokens = deps.secretsManager
		}
		controllers = append(controllers, cloudflaretunnel.New(deps.db, tunnelTokens, deps.runtime,
			cloudflaretunnel.WithContainerPrefix(deps.networkPrefix),
			cloudflaretunnel.WithInstanceID(deps.instanceID),
			cloudflaretunnel.WithOriginPorts(tunnelOriginPorts(ingressHTTPSAddr(), httpAddr())...)))

		var tailscaleKeys tailscale.KeyResolver
		if deps.secretsManager != nil {
			tailscaleKeys = deps.secretsManager
		}
		controllers = append(controllers, tailscale.New(deps.db, tailscaleKeys, deps.runtime,
			tailscale.WithContainerPrefix(deps.networkPrefix),
			tailscale.WithInstanceID(deps.instanceID),
			tailscale.WithDashboardOrigin(tailnet.DashboardOrigin(httpAddr())),
			tailscale.WithAppTarget(func(s *store.DesiredService) tailscale.AppTarget {
				if s.AppID == "" {
					return tailscale.AppTarget{}
				}
				return tailscale.AppTarget{Network: application.NetworkName(deps.networkPrefix, s.AppID), Alias: application.ServiceAlias(s)}
			})))

		// The registry credential is generated when an operator enables the registry, so this only resolves an existing one.
		var registryCreds registryreconcile.CredentialResolver
		if deps.secretsManager != nil {
			registryCreds = deps.secretsManager
		}
		controllers = append(controllers, registryreconcile.New(deps.db, registryCreds, deps.runtime, registryreconcile.WithContainerPrefix(deps.networkPrefix)))

		controllers = append(controllers, newObjectStorageController(deps.db, deps.secretsManager, deps.runtime, deps.networkPrefix))

		// requiredPorts matches the API's list, so the write-time refusal and this skip never disagree.
		controllers = append(controllers, firewallreconcile.New(deps.db, firewall.New(deps.firewallRulePrefix), firewallreconcile.WithRequiredPorts(platformRequiredPorts()), firewallreconcile.WithLogger(deps.logger)))

		// Exposure restrictions re-assert DOCKER-USER rules after a reboot or Docker restart.
		controllers = append(controllers, exposurereconcile.New(deps.db, newExposureManager(deps.firewallRulePrefix), deps.logger, exposurereconcile.WithPodmanCheck(runtimeIsPodman(deps.runtime))))

		if deps.meshCfg != nil {
			controllers = append(controllers, meshreconcile.New(deps.meshCfg.localNodeID, deps.db, deps.meshCfg.coordinator, deps.meshCfg.resolver, meshreconcile.WithLogger(deps.logger), meshreconcile.WithHiddenApps(privateNetworkHiddenApps(deps.db)), meshreconcile.WithInternalNames(func(ctx context.Context) bool {
				s := deps.settingsService()
				return s != nil && s.Bool(ctx, runtimesettings.KeyDNSInternalNamesEnabled)
			})))
		}
		return controllers, nil
	}
}

// removeAnonVolumesOption wires deploy.remove_anonymous_volumes into every controller that removes containers,
// including delete teardown, which builds its own controllers.
func removeAnonVolumesOption(settings func() *runtimesettings.Service) application.Option {
	return application.WithRemoveAnonymousVolumes(func(ctx context.Context) bool {
		s := settings()
		return s != nil && s.Bool(ctx, runtimesettings.KeyDeployRemoveAnonymousVolumes)
	})
}

// stopFirstDefaultOption wires deploy.stop_first_default into the controllers that plan a handoff.
func stopFirstDefaultOption(settings func() *runtimesettings.Service) application.Option {
	return application.WithStopFirstDefault(func(ctx context.Context) bool {
		s := settings()
		return s == nil || s.Bool(ctx, runtimesettings.KeyDeployStopFirstDefault)
	})
}

// instantUndoOption wires deploy.instant_undo, which APP_INSTANT_UNDO_ENABLED only seeds.
func instantUndoOption(settings func() *runtimesettings.Service) application.Option {
	return application.WithInstantUndoSwitch(func(ctx context.Context) bool {
		s := settings()
		return s != nil && s.Bool(ctx, runtimesettings.KeyDeployInstantUndo)
	})
}

// napWakeRetryOption keeps a napped wake retrying for appsleep.nap_wake_env_retry.
func napWakeRetryOption(deps dynamicSourceDeps) application.Option {
	return application.WithNapEnvRetry(func(ctx context.Context) time.Duration {
		if s := deps.settingsService(); s != nil {
			return s.Duration(ctx, runtimesettings.KeyAppSleepNapWakeEnvRetry)
		}
		return 0
	})
}

// napReclaimOption releases a napping app's memory to swap, while appsleep.nap_reclaim is on.
func napReclaimOption(deps dynamicSourceDeps) application.Option {
	r := &napmem.Reclaimer{
		Host: napmem.CgroupFS{},
		Enabled: func(ctx context.Context) bool {
			s := deps.settingsService()
			return s != nil && s.Bool(ctx, runtimesettings.KeyAppSleepNapReclaim)
		},
		ChunkBytes: func(ctx context.Context) int64 {
			if s := deps.settingsService(); s != nil {
				return int64(s.Int(ctx, runtimesettings.KeyAppSleepNapReclaimChunkMB)) << 20
			}
			return 0
		},
		Record: deps.db.SetNapFreedMemory,
		Logger: deps.logger,
	}
	return application.WithNapReclaim(r.Release)
}

// migrationPreDeployCheck applies the live migration safety mode to a pre-deploy command. When the
// mode cannot be read, a command with findings is refused.
func migrationPreDeployCheck(settings func() *runtimesettings.Service) func(context.Context, string) (string, error) {
	return func(ctx context.Context, command string) (string, error) {
		s := settings()
		if s == nil {
			return unreadableMigrationMode(command, errors.New("runtime settings are not available"))
		}
		mode, err := s.StringChecked(ctx, runtimesettings.KeyMigrationLintMode)
		if err != nil {
			return unreadableMigrationMode(command, err)
		}
		return migrationlint.CheckCommand(mode, command, s.Limit(ctx, runtimesettings.KeyMigrationLintMaxFindings))
	}
}

func unreadableMigrationMode(command string, cause error) (string, error) {
	notice, err := migrationlint.CheckCommand(migrationlint.ModeBlock, command, runtimesettings.LimitDefault(runtimesettings.KeyMigrationLintMaxFindings))
	if err != nil {
		return notice, fmt.Errorf("%w (mode unreadable: %w)", err, cause)
	}
	return notice, nil
}

// registryHostMatch reads registry.match_credentials_by_host for each pull, off without a settings service.
func registryHostMatch(settings func() *runtimesettings.Service) func(context.Context) bool {
	return func(ctx context.Context) bool {
		s := settings()
		return s != nil && s.Bool(ctx, runtimesettings.KeyRegistryMatchCredentialsByHost)
	}
}

// releaseNeedsApproval reports whether an environment holds saved changes back until an approved deploy. An
// unreadable environment or setting is an error, so nothing is released on a guess.
func releaseNeedsApproval(deps dynamicSourceDeps) func(context.Context, string) (bool, error) {
	return func(ctx context.Context, environmentID string) (bool, error) {
		if environmentID == "" {
			return false, nil
		}
		env, err := deps.db.GetEnvironment(ctx, environmentID)
		if errors.Is(err, store.ErrEnvironmentNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		settings := deps.settingsService()
		if settings == nil {
			return env.Protected, nil
		}
		return api.DeployNeedsApproval(ctx, settings, env)
	}
}

// appOptionsFor builds the options every application.Controller shares:
// the reconcile path and scheduled job containers both resolve a service's
// env, volumes and network through them.
func appOptionsFor(deps dynamicSourceDeps) []application.Option {
	// Storage targets and database attachments need no master key; only their credentials do.
	sharedEnvResolver := sharedenv.NewResolver(deps.db, deps.secretsManager)
	appOpts := []application.Option{
		application.WithStopGrace(application.StopGraceFromEnv(os.Getenv)),
		removeAnonVolumesOption(deps.settingsService),
		stopFirstDefaultOption(deps.settingsService),
		instantUndoOption(deps.settingsService),
		requestHolderOption(deps.settingsService),
		napReclaimOption(deps), napWakeRetryOption(deps),
		application.WithDeployRecorder(deps.telemetryDB),
		application.WithNodeCPULimit(nodeCPULimitSupport(deps.onboardingReports)),
		application.WithHookRunRecorder(deps.db),
		application.WithHookTimeoutSource(func(ctx context.Context) time.Duration {
			if s := deps.settingsService(); s != nil {
				if d := s.Duration(ctx, runtimesettings.KeyDeployHookTimeout); d > 0 {
					return runtimesettings.ClampDeployHookTimeout(d)
				}
			}
			return 0
		}),
		application.WithPreDeployCheck(migrationPreDeployCheck(deps.settingsService)),
		application.WithAutoHost(func(ctx context.Context, app string) (string, bool) {
			if deps.livePublicHosts == nil {
				return "", false
			}
			live, _ := deps.livePublicHosts(ctx)
			return ingressdriver.LoadFallbackResolver(ctx, deps.db, live).Domain(app)
		}),
		application.WithProbeAttemptRecorder(deps.db),
		application.WithWakeProbe(deps.db, appsleep.ConfigFromEnv(os.Getenv).WakeProbeInterval),
		application.WithStorageTargets(deps.db),
		application.WithBucketBindings(deps.db),
		application.WithObjectGateway(application.ObjectGateway{
			NodeID: localNodeIDOf(deps), Endpoint: objectstorage.InternalEndpoint(deps.networkPrefix), Region: objectstore.BuiltinRegion,
		}),
		application.WithDatabaseAttachments(deps.db),
		application.WithModelAttachments(deps.db, newModelHostResolver().BaseURL),
		application.WithAppEmailEnv(appEmailEnv(deps)),
		application.WithSystemEnv(systemEnvSource(deps)),
		application.WithCredentialBroker(deps.db, brokerSettingsFor(deps)),
		application.WithImageMirrorFallbacks(func(ctx context.Context) []string {
			if s := deps.settingsService(); s != nil {
				return s.List(ctx, runtimesettings.KeyRegistryMirrorFallbacks)
			}
			return nil
		}),
		application.WithBrokerMemory(func(ctx context.Context) int {
			if s := deps.settingsService(); s != nil {
				return s.Int(ctx, runtimesettings.KeyEgressBrokerMemoryMiB)
			}
			return 0
		}),
		application.WithDatabaseScope(deps.db),
		application.WithVaultSettings(deps.db),
		application.WithSecretSources(currentSecretSources),
		application.WithLostImageHandler(currentLostImageHandler),
		application.WithLegacyVaultPrefixes(func(ctx context.Context) []string {
			if s := deps.settingsService(); s != nil {
				return s.List(ctx, runtimesettings.KeyVaultLegacyAllowedPrefixes)
			}
			return nil
		}),
		application.WithVaultResolver(vault.NewResolverWith(vault.TunablesFrom(deps.settingsService()))),
		application.WithRegistryCredentials(deps.db),
		application.WithRegistryCredentialHostMatch(registryHostMatch(deps.settingsService)),
		application.WithRegistryPullTokens(func(image string) (string, bool, error) {
			t := builtinRegistryTokens()
			if t == nil {
				return "", false, nil
			}
			return t.MintPullForImage(image)
		}, registryreconcile.TokenAuthActive),
		application.WithProjectEnv(sharedEnvResolver),
		application.WithOrganizationEnv(sharedEnvResolver),
		application.WithEnvironmentEnv(sharedEnvResolver),
		application.WithAppIntegrations(deps.db),
		application.WithConditionReader(deps.db),
		application.WithNetworkPrefix(deps.networkPrefix),
		application.WithInstanceID(deps.instanceID),
		application.WithFence(func(ctx context.Context, svc string) context.Context {
			return agent.FenceCtx(ctx, deps.db.ServiceFenceToken, svc)
		}),
		application.WithLivenessTracker(deps.livenessTracker),
		application.WithRestartBackoff(deps.restartBackoff),
		application.WithHandoffBackoff(deps.handoffBackoff),
		application.WithHealthDefaults(healthDefaultsLive(deps.settingsService)),
		application.WithRolloutRecorder(rolloutRecorderFor(deps.db, deps.previewNotifier)),
		application.WithInspectFailThreshold(func(ctx context.Context) int {
			if s := deps.settingsService(); s != nil {
				return s.Int(ctx, runtimesettings.KeyReconcileInspectFailThreshold)
			}
			return 0
		}),
		application.WithAppliedConfigRecorder(deps.db),
		application.WithPreviousReleaseHold(previousReleaseHold(deps.logger)),
		application.WithWorkerStableAfter(func(ctx context.Context) time.Duration {
			if s := deps.settingsService(); s != nil {
				return time.Duration(s.Int(ctx, runtimesettings.KeyDeploysWorkerStableSeconds)) * time.Second
			}
			return 0
		}),
		application.WithInitTimeout(func(ctx context.Context) time.Duration {
			if s := deps.settingsService(); s != nil {
				return time.Duration(s.Int(ctx, runtimesettings.KeyDeploysInitTimeoutSeconds)) * time.Second
			}
			return 0
		}),
		application.WithPinnedPortRetry(pinnedPortRetry(deps.logger)),
		application.WithStartupWatch(startupWatch(deps.logger)),
		application.WithExitRecorder(deps.db),
		application.WithProbeLimits(probe.LimitsFromEnv(os.LookupEnv)),
		application.WithNodeGPU(modelNodes{db: deps.db, localNodeID: localNodeIDOf(deps)}),
		application.WithLocalNodeID(localNodeIDOf(deps)),
		application.WithMeshPaths(newMeshPathResolver(deps.meshCfg, deps.db)),
		application.WithMeshRetry(func(ctx context.Context) time.Duration {
			if s := deps.settingsService(); s != nil {
				return time.Duration(s.Int(ctx, runtimesettings.KeyMeshReadyRetrySeconds)) * time.Second
			}
			return 0
		}),
	}
	appOpts = append(appOpts, application.WithShareMounts(newShareMounts(deps.db, deps.secretsManager)))
	appOpts = append(appOpts, deps.deployGate.appOptions(deps.db)...)
	// Always on: a quorum app (KRaft) is not ready until its siblings run, so a blocking wait would starve them even with one worker.
	appOpts = append(appOpts, application.WithReadinessRequeue(pendingReadiness(), application.ReadinessRequeueFromEnv(os.Getenv)))
	skewHold, _ := nextSkewOptions(context.Background(), deps.db, deps.logger)
	appOpts = append(appOpts, skewHold)
	if deps.deployWindows != nil {
		appOpts = append(appOpts, application.WithDeployWindows(deps.deployWindows))
	}
	if deps.restartPolicy != nil {
		appOpts = append(appOpts, application.WithRestartPolicy(deps.restartPolicy))
	}
	if deps.elevatedCaps != nil {
		appOpts = append(appOpts, application.WithElevatedCaps(deps.elevatedCaps))
	}
	if deps.hostNetworkGrant != nil || deps.devicesGrant != nil {
		appOpts = append(appOpts, application.WithHostGrants(deps.hostNetworkGrant, deps.devicesGrant))
	}
	if deps.meshCfg != nil {
		appOpts = append(appOpts, application.WithDeviceGrants(deps.db, deps.meshCfg.localNodeID, dockerguard.HostDeviceFS()))
	}
	if deps.dockerAPI != nil {
		appOpts = append(appOpts, application.WithDockerAPI(deps.dockerAPI))
	}
	if deps.workloadIdentity != nil {
		appOpts = append(appOpts, application.WithWorkloadIdentity(deps.workloadIdentity))
	}
	if deps.dependsOnTimeout != nil {
		appOpts = append(appOpts, application.WithDependsOnTimeout(deps.dependsOnTimeout))
	}
	if deps.startAfterTimeout != nil {
		appOpts = append(appOpts, application.WithStartAfter(startAfterResolver(deps), deps.startAfterTimeout))
	}
	if deps.retainedDeploys != nil {
		appOpts = append(appOpts, application.WithRetainedDeploys(deps.retainedDeploys))
	}
	if deps.secretsManager != nil {
		// A retained deploy URL runs its app's config, so it reads the app's secrets.
		// A secret holding a doppler:// or infisical:// reference resolves live at container create.
		appOpts = append(appOpts, application.WithSecretResolver(secretprovider.EnvResolver{
			Inner:     application.ReleasedSecrets{Inner: deployurls.ParentSecrets{Inner: deps.secretsManager, Apps: deps.db}},
			Providers: secretprovider.Store{Secrets: deps.secretsManager},
			Resolver:  secretprovider.Default(),
			Tunables:  secretprovider.TunablesFrom(deps.settingsService()),
		}), application.WithReleasedSettings(deps.db, deps.secretsManager, releaseNeedsApproval(deps)))
	}
	if deps.meshDNSAddr != "" {
		appOpts = append(appOpts, application.WithMeshDNSAddr(deps.meshDNSAddr))
	}
	if deps.meshCfg != nil && deps.meshCfg.gatewayDNS != nil {
		appOpts = append(appOpts, application.WithMeshDNSFunc(deps.meshCfg.gatewayDNS.dnsFor))
	}
	if deps.meshDNSAddr != "" && deps.meshCfg != nil && deps.meshCfg.resolver != nil {
		appOpts = append(appOpts, application.WithMeshZone(deps.meshCfg.resolver.Zone()))
	}
	if deps.meshCfg != nil && deps.meshCfg.resolver != nil {
		appOpts = append(appOpts, application.WithMeshDatabases(meshDatabaseConfig(deps)))
	}
	return appOpts
}

// nodeOfflineControllerFor keeps an unreachable node's app from showing a stale Ready.
func nodeOfflineControllerFor(ctx context.Context, deps dynamicSourceDeps, svc store.DesiredService) reconcile.Controller {
	name, since := offlineNodeFacts(ctx, deps, svc.NodeID)
	return application.NewNodeOfflineController(svc.Name, name, since)
}

// offlineNodeFacts is the node's name and when it was last seen, the id and zero when it has no row.
func offlineNodeFacts(ctx context.Context, deps dynamicSourceDeps, nodeID string) (name string, since time.Time) {
	n, err := deps.db.GetNode(ctx, nodeID)
	if err != nil || n == nil {
		return nodeID, time.Time{}
	}
	if n.LastSeenAt != nil {
		since = *n.LastSeenAt
	}
	return n.Name, since
}

// nodeRecentlyRecovered is true when the node went back online within
// APP_NODE_RECOVERY_WINDOW (default 2m).
func nodeRecentlyRecovered(ctx context.Context, deps dynamicSourceDeps, nodeID string) bool {
	if nodeID == "" {
		return false
	}
	window := 2 * time.Minute
	if d, err := time.ParseDuration(os.Getenv("APP_NODE_RECOVERY_WINDOW")); err == nil && d > 0 {
		window = d
	}
	events, err := deps.db.ListNodeStatusEvents(ctx, nodeID, 1)
	return err == nil && len(events) == 1 && events[0].ToStatus == store.NodeStatusOnline && time.Since(events[0].CreatedAt) < window
}

// withServiceRevisions tags each app's controller with the revision of its row, so a retry,
// restart or edit runs at once instead of waiting out the backoff of earlier failures.
func withServiceRevisions(controllers []reconcile.Controller, services []store.DesiredService) []reconcile.Controller {
	revs := make(map[string]string, len(services))
	for _, svc := range services {
		revs[application.ControllerName(svc.Name)] = fmt.Sprintf("%s/%d/%s/%t/%s", svc.Incarnation, svc.Rev, svc.RestartNonce, svc.Suspended, svc.NodeID)
	}
	return withRevisions(controllers, revs)
}

// databaseRevision moves on every saved change. A promotion moves only the node.
func databaseRevision(d store.DesiredDatabase) string {
	return fmt.Sprintf("%s/%s/%s", d.InstanceID, d.UpdatedAt, d.NodeID)
}

// withDatabaseRevisions is withServiceRevisions for databases.
func withDatabaseRevisions(controllers []reconcile.Controller, databases []store.DesiredDatabase) []reconcile.Controller {
	revs := make(map[string]string, len(databases))
	for _, d := range databases {
		revs[database.ControllerName(d.Name)] = databaseRevision(d)
	}
	return withRevisions(controllers, revs)
}

// withModelRevisions is withServiceRevisions for models. UpdatedAt and LastActiveAt stay out:
// a crash looping engine and gateway traffic move them, which would keep the breaker from opening.
func withModelRevisions(controllers []reconcile.Controller, list []store.Model) []reconcile.Controller {
	revs := make(map[string]string, len(list))
	for _, m := range list {
		revs[models.ControllerName(m.Name)] = fmt.Sprintf("%d/%d/%t/%t/%s/%d/%q/%s", m.CreatedAt.UnixNano(), m.RestartNonce, m.Deleting,
			m.HFTokenSet, m.Residency, m.IdleTTLSeconds, m.SwapGroup, m.NodeID)
	}
	return withRevisions(controllers, revs)
}

func withRevisions(controllers []reconcile.Controller, revs map[string]string) []reconcile.Controller {
	for i, c := range controllers {
		if rev, ok := revs[c.Name()]; ok {
			controllers[i] = reconcile.WithRevision(c, rev)
		}
	}
	return controllers
}

// appControllersFor builds one application.Controller per service,
// skipping (with a warning) any whose node isn't currently reachable.
func appControllersFor(ctx context.Context, deps dynamicSourceDeps, services []store.DesiredService) []reconcile.Controller {
	appOpts := appOptionsFor(deps)
	snap := application.NewPassSnapshot(application.SnapshotMaxAgeFromEnv(os.Getenv)).ShareNodes(deps.snapNodes)
	controllers := make([]reconcile.Controller, 0, len(services))
	targets := map[string]*prefetchNode{}
	cleanup := newSpreadCleanup(ctx, deps, services)
	live := make(map[string]bool, len(services))
	for _, svc := range services {
		live[svc.Name] = true
	}
	spreadHookState().Retain(live)
	spreadInspectState().Retain(live)
	if deps.spreadNodes != nil {
		deps.spreadNodes.Observe(services)
	}
	for _, svc := range services {
		nodeID := runtimeNodeID(deps, svc.NodeID)
		if deps.lanes != nil {
			deps.lanes.Set("application/"+svc.Name, nodeID)
		}
		svcRuntime, err := resolveNodeTransport(deps.runtime, deps.agentRegistry, nodeID)
		spread := spreadWanted(ctx, deps, svc, cleanup)
		if err != nil && spread && svc.NodeID != "" {
			// A home node whose row is gone cannot come back, so keep the plain offline status.
			if _, gerr := deps.db.GetNode(ctx, svc.NodeID); errors.Is(gerr, store.ErrNodeNotFound) {
				spread = false
			}
		}
		if err != nil && !spread {
			deps.logger.Warn("skipping service for this reconcile pass: node transport unavailable",
				slog.String("service", svc.Name), slog.String("node_id", svc.NodeID), slog.String("error", err.Error()))
			controllers = append(controllers, nodeOfflineControllerFor(ctx, deps, svc))
			continue
		}
		if spread {
			plan := deps.spreadPlan
			if plan == nil {
				plan = func(context.Context, *store.DesiredService) ([]string, string) { return nil, "" }
			}
			controllers = append(controllers, spreadControllerFor(ctx, deps, svc, appOpts, snap, plan, cleanup))
			// A down home node has no runtime to prefetch from; the wrapper builds its offline sub.
			if !svc.Suspended {
				var homeRT docker.Runtime
				if err == nil {
					homeRT = svcRuntime
				}
				spreadPrefetch(deps, svc, targets, homeRT, nodeID)
			}
			continue
		}
		svcOpts := append(appOpts[:len(appOpts):len(appOpts)], application.WithHomeNode(svc.NodeID), application.WithPassSnapshot(snap, nodeID), application.WithImageIDCache(deps.imageIDs, nodeID), application.WithNodeRecovering(nodeRecentlyRecovered(ctx, deps, svc.NodeID)))
		appCtl := reconcile.Controller(application.New(svc.Name, deps.db, svcRuntime, svcOpts...))
		if svc.NodeID != "" {
			// Only a placed app can have attempts queued for an offline node.
			appCtl = application.WithPendingAttemptResolution(appCtl, svc.Name, deps.db)
		}
		controllers = append(controllers, appCtl)
		if !svc.Suspended {
			n := targets[nodeID]
			if n == nil {
				n = &prefetchNode{rt: svcRuntime}
				targets[nodeID] = n
			}
			n.names = append(n.names, replicaTargets(svc)...)
		}
	}
	// Only the local prefetch is waited for: remote apps run on their own
	// lanes and fall back to direct lookups until their node's batch lands.
	for nodeID, n := range targets {
		if nodeID == "" {
			snap.Prefetch(ctx, nodeID, n.rt, n.names)
			continue
		}
		go snap.Prefetch(context.WithoutCancel(ctx), nodeID, n.rt, n.names)
	}
	controllers = append(controllers, application.NewDeleteFinalizer(deps.db, func(nodeID string) (docker.Runtime, error) {
		return resolveNodeTransport(deps.runtime, deps.agentRegistry, runtimeNodeID(deps, nodeID))
	}, deps.logger, application.WithNetworkPrefix(deps.networkPrefix), application.WithInstanceID(deps.instanceID), application.WithSpreadNodes(deps.spreadNodes), removeAnonVolumesOption(deps.settingsService)))
	return controllers
}

// A database whose credentials fail to resolve still gets a controller, and is retried on the next pass.
func databaseControllersFor(ctx context.Context, deps dynamicSourceDeps, databases []store.DesiredDatabase) []reconcile.Controller {
	controllers := make([]reconcile.Controller, 0, len(databases))
	live := make([]string, 0, len(databases))
	for _, desired := range databases {
		live = append(live, desired.Name)
	}
	databaseSharedState().Retain(live)
	for _, desired := range databases {
		dbRuntime, err := resolveNodeTransport(deps.runtime, deps.agentRegistry, runtimeNodeID(deps, desired.NodeID))
		if err != nil {
			deps.logger.Warn("skipping database for this reconcile pass: node transport unavailable",
				slog.String("database", desired.Name), slog.String("node_id", desired.NodeID), slog.String("error", err.Error()))
			nodeName, since := offlineNodeFacts(ctx, deps, desired.NodeID)
			controllers = append(controllers, database.NewNodeOfflineController(desired.Name, nodeName, since))
			continue
		}
		dbOpts := databaseCredentialOpts(ctx, deps, desired)
		if deps.meshDNSAddr != "" {
			dbOpts = append(dbOpts, database.WithMeshDNSAddr(deps.meshDNSAddr))
		}
		if deps.meshCfg != nil && deps.meshCfg.gatewayDNS != nil {
			nodeID := desired.NodeID
			dbOpts = append(dbOpts, database.WithMeshDNSFunc(func() []string { return deps.meshCfg.gatewayDNS.dnsFor(nodeID) }))
		}
		if deps.meshCfg != nil {
			dbOpts = append(dbOpts, database.WithMeshEndpoint(newMeshPathResolver(deps.meshCfg, deps.db), deps.db))
		}
		dbOpts = append(dbOpts, database.WithProvisionRecorder(provisionRecorder(deps.db)))
		if deps.restartPolicy != nil {
			dbOpts = append(dbOpts, database.WithRestartPolicy(deps.restartPolicy))
		}
		dbOpts = append(dbOpts, database.WithHomeNode(desired.NodeID), database.WithSharedState(databaseSharedState()), database.WithRemoteNode(runtimeNodeID(deps, desired.NodeID) != ""))
		dbOpts = append(dbOpts, database.WithAgentVersion(agentVersionLookup(deps)))
		dbOpts = append(dbOpts, database.WithParamsMaxMemory(func() int {
			if svc := deps.settingsService(); svc != nil {
				return svc.DatabaseParamsMaxMemoryMB(context.Background())
			}
			return 0
		}))
		dbOpts = append(dbOpts, database.WithVolumeChownTimeout(func() time.Duration {
			if svc := deps.settingsService(); svc != nil {
				return svc.Duration(context.Background(), runtimesettings.KeyDatabaseVolumeChownTimeout)
			}
			return 0
		}))
		if svc := deps.settingsService(); svc != nil {
			dbOpts = append(dbOpts, database.WithOomScoreAdj(func() int {
				return svc.Int(context.Background(), runtimesettings.KeyDatabaseOomScoreAdj)
			}))
		}
		dbOpts = append(dbOpts, database.WithCrashLoopSettings(func() (int, time.Duration) {
			svc := deps.settingsService()
			if svc == nil {
				return 0, 0
			}
			ctx := context.Background()
			return svc.Limit(ctx, runtimesettings.KeyDBCrashLoopRestarts),
				time.Duration(svc.Limit(ctx, runtimesettings.KeyDBCrashLoopWindowSeconds)) * time.Second
		}))
		dbOpts = append(dbOpts, database.WithNodeCPULimit(nodeCPULimitSupport(deps.onboardingReports)))
		controllers = append(controllers, database.New(desired.Name, deps.db, dbRuntime, dbOpts...))
	}
	return controllers
}

var (
	spreadHookOnce sync.Once
	spreadHookInst *application.SpreadHookState
)

// spreadHookState is shared so an owed post-deploy hook survives the per-pass controller rebuild.
func spreadHookState() *application.SpreadHookState {
	spreadHookOnce.Do(func() { spreadHookInst = application.NewSpreadHookState() })
	return spreadHookInst
}

var (
	spreadInspectOnce sync.Once
	spreadInspectInst *application.SpreadInspectState
)

// spreadInspectState is shared so the inspect failure count survives the per-pass controller rebuild.
func spreadInspectState() *application.SpreadInspectState {
	spreadInspectOnce.Do(func() { spreadInspectInst = application.NewSpreadInspectState() })
	return spreadInspectInst
}

var (
	pendingReadinessOnce sync.Once
	pendingReadinessInst *application.PendingReadiness
)

// pendingReadiness is shared so a candidate's readiness wait survives the per-pass controller rebuild.
func pendingReadiness() *application.PendingReadiness {
	pendingReadinessOnce.Do(func() { pendingReadinessInst = application.NewPendingReadiness() })
	return pendingReadinessInst
}

var (
	databaseSharedOnce sync.Once
	databaseSharedInst *database.SharedState
)

// databaseSharedState is shared so params watches and recreate guards survive the per-pass controller rebuild.
func databaseSharedState() *database.SharedState {
	databaseSharedOnce.Do(func() { databaseSharedInst = database.NewSharedState() })
	return databaseSharedInst
}

var (
	provisionRecorderOnce sync.Once
	provisionRecorderInst *dbprovision.Recorder
)

// provisionRecorder is shared so its duplicate-event suppression survives reconcile passes.
func provisionRecorder(s dbprovision.Store) *dbprovision.Recorder {
	provisionRecorderOnce.Do(func() { provisionRecorderInst = dbprovision.NewRecorder(s) })
	return provisionRecorderInst
}

// databaseCredentialOpts resolves desired's engine-specific credential
// option, logging and skipping (not failing) on a transient error.
func databaseCredentialOpts(ctx context.Context, deps dynamicSourceDeps, desired store.DesiredDatabase) []database.Option {
	var opts []database.Option
	switch desired.Engine {
	case store.EnginePostgres:
		creds, err := postgresCredentialsFor(ctx, deps.secretsManager, desired.Name)
		if err != nil {
			deps.logger.Warn("skipping postgres credentials for this reconcile pass",
				slog.String("database", desired.Name), slog.String("error", err.Error()))
		} else if creds != nil {
			opts = append(opts, database.WithPostgresCredentials(creds))
		}
		opts = append(opts, databaseTLSOpt(ctx, deps, desired.Name, desired.Engine)...)
		opts = append(opts, database.WithSlowQueryThreshold(deps.databaseSlowQueryThresholdMs))
	case store.EngineRedis, store.EngineValkey, store.EngineKeyDB, store.EngineDragonfly:
		opts = append(opts, databaseTLSOpt(ctx, deps, desired.Name, desired.Engine)...)
		creds, err := redisCredentialsFor(ctx, deps.secretsManager, desired.Name)
		if err != nil {
			deps.logger.Warn("holding redis for this reconcile pass, password unreadable",
				slog.String("database", desired.Name), slog.String("error", err.Error()))
			opts = append(opts, database.WithRedisCredentialsBlocked())
		} else if creds != nil {
			opts = append(opts, database.WithRedisCredentials(creds))
		}
	case store.EngineMySQL:
		creds, err := mysqlCredentialsFor(ctx, deps.secretsManager, desired.Name)
		if err != nil {
			deps.logger.Warn("skipping mysql credentials for this reconcile pass",
				slog.String("database", desired.Name), slog.String("error", err.Error()))
		} else if creds != nil {
			opts = append(opts, database.WithMySQLCredentials(creds))
		}
		opts = append(opts, databaseTLSOpt(ctx, deps, desired.Name, desired.Engine)...)
		opts = append(opts, database.WithSlowQueryThreshold(deps.databaseSlowQueryThresholdMs))
	case store.EngineMongoDB, store.EngineDocumentDB:
		creds, err := mongoCredentialsFor(ctx, deps.secretsManager, desired.Name)
		if err != nil {
			deps.logger.Warn("skipping mongodb credentials for this reconcile pass",
				slog.String("database", desired.Name), slog.String("error", err.Error()))
		} else if creds != nil {
			opts = append(opts, database.WithMongoDBCredentials(creds))
		}
		// DocumentDB's gateway manages its own certificate.
		if desired.Engine == store.EngineMongoDB {
			opts = append(opts, databaseTLSOpt(ctx, deps, desired.Name, desired.Engine)...)
		}
	case store.EngineMariaDB:
		creds, err := mariadbCredentialsFor(ctx, deps.secretsManager, desired.Name)
		if err != nil {
			deps.logger.Warn("skipping mariadb credentials for this reconcile pass",
				slog.String("database", desired.Name), slog.String("error", err.Error()))
		} else if creds != nil {
			opts = append(opts, database.WithMariaDBCredentials(creds))
		}
		opts = append(opts, databaseTLSOpt(ctx, deps, desired.Name, desired.Engine)...)
	case store.EngineClickHouse:
		creds, err := clickhouseCredentialsFor(ctx, deps.secretsManager, desired.Name)
		if err != nil {
			deps.logger.Warn("skipping clickhouse credentials for this reconcile pass",
				slog.String("database", desired.Name), slog.String("error", err.Error()))
		} else if creds != nil {
			opts = append(opts, database.WithClickHouseCredentials(creds))
		}
		explorer, err := clickhouseExplorerPasswordFor(ctx, deps.secretsManager, desired.Name)
		if err != nil {
			deps.logger.Warn("skipping clickhouse explorer user for this reconcile pass",
				slog.String("database", desired.Name), slog.String("error", err.Error()))
		}
		opts = append(opts, database.WithClickHouseExplorer(explorer, clickhouseExplorerSettings(deps)))
		opts = append(opts, databaseTLSOpt(ctx, deps, desired.Name, desired.Engine)...)
	case store.EngineMeilisearch, store.EngineQdrant, store.EngineTypesense, store.EngineNATS, store.EngineRabbitMQ:
		creds, err := apiKeyCredentialsFor(ctx, deps.secretsManager, desired.Name, desired.Engine)
		if err != nil {
			deps.logger.Warn("skipping api key for this reconcile pass",
				slog.String("database", desired.Name), slog.String("engine", desired.Engine), slog.String("error", err.Error()))
		} else if creds != nil {
			opts = append(opts, database.WithAPIKeyCredentials(creds))
		}
		opts = append(opts, databaseTLSOpt(ctx, deps, desired.Name, desired.Engine)...)
	}
	return opts
}

// Logs and skips on a transient error, like the other credential options.
func databaseTLSOpt(ctx context.Context, deps dynamicSourceDeps, dbName, engine string) []database.Option {
	optional := false
	if engine != store.EnginePostgres {
		mode, err := deps.db.GetDatabaseTLSMode(ctx, dbName)
		if err != nil {
			deps.logger.Warn("skipping tls mode for this reconcile pass", slog.String("database", dbName), slog.String("error", err.Error()))
			return nil
		}
		if !store.DatabaseTLSEffective(engine, mode) {
			return []database.Option{database.WithTLSDisabled()}
		}
		if mode == store.DatabaseTLSModeOptional {
			optional = true
		}
	}
	material, err := tlsMaterialFor(ctx, deps.secretsManager, dbName)
	if err != nil {
		deps.logger.Warn("skipping tls material for this reconcile pass",
			slog.String("database", dbName), slog.String("error", err.Error()))
		return nil
	}
	if material == nil {
		return nil
	}
	opts := []database.Option{database.WithTLS(material)}
	if optional {
		opts = append(opts, database.WithTLSOptional())
	}
	return opts
}

// An empty nodeID means local. A disconnected node returns agent.ErrNodeNotRegistered, which callers skip for this pass.
func resolveNodeTransport(local docker.Runtime, registry *agent.Registry, nodeID string) (docker.Runtime, error) {
	if nodeID == "" {
		return local, nil
	}
	return registry.Resolve(nodeID)
}

// resolveNodeTransport treats only the empty string as local.
func runtimeNodeID(deps dynamicSourceDeps, nodeID string) string {
	if nodeID == "" || nodeID == localNodeIDOf(deps) {
		return ""
	}
	return nodeID
}

// nodeSlowness reads a remote node's slow flag off its live session.
func nodeSlowness(registry *agent.Registry) func(string) (time.Time, bool, bool) {
	return func(nodeID string) (time.Time, bool, bool) {
		if registry == nil {
			return time.Time{}, false, false
		}
		t, err := registry.Get(nodeID)
		if err != nil {
			return time.Time{}, false, false
		}
		s, ok := t.(interface{ SlowSince() (time.Time, bool) })
		if !ok {
			return time.Time{}, false, false
		}
		since, slow := s.SlowSince()
		return since, slow, true
	}
}

// nodePendingExpireAfter reads APP_NODE_PENDING_EXPIRE_AFTER: how long an enrolled node may stay unconnected before it is removed. 0 disables.
func nodePendingExpireAfter() time.Duration {
	raw := os.Getenv("APP_NODE_PENDING_EXPIRE_AFTER")
	if raw == "" {
		return time.Hour
	}
	if d, err := time.ParseDuration(raw); err == nil && d >= 0 {
		return d
	}
	return time.Hour
}

type prefetchNode struct {
	rt    docker.Runtime
	names []string
}

// replicaTargets are the container names the application controller will look up for svc this pass.
func replicaTargets(svc store.DesiredService) []string {
	replicas := svc.Replicas
	if replicas <= 0 {
		replicas = store.DefaultReplicas
	}
	names := make([]string, replicas)
	for i := range names {
		names[i] = application.ReplicaContainerName(svc.Name, application.NameImage(svc), svc.RestartNonce, i)
	}
	return names
}

// runtimeIsPodman reports whether the live engine identifies as Podman.
func runtimeIsPodman(rt docker.Runtime) func(context.Context) bool {
	return func(ctx context.Context) bool {
		c, ok := rt.(interface {
			Runtime() docker.RuntimeInfo
			EngineIdentity(context.Context) (docker.EngineIdentity, error)
		})
		if !ok {
			return false
		}
		kind := c.Runtime().Kind
		if id, err := c.EngineIdentity(ctx); err == nil {
			kind = docker.RefineKind(kind, id)
		}
		return kind == docker.RuntimeKindPodman
	}
}

// agentVersionLookup reports the agent build of a database's node, so the
// controller can hold back destructive drift decisions on an outdated agent.
func agentVersionLookup(deps dynamicSourceDeps) database.AgentVersionLookup {
	return func(ctx context.Context, nodeID string) (string, bool, error) {
		id := runtimeNodeID(deps, nodeID)
		if id == "" {
			return "", false, nil
		}
		n, err := deps.db.GetNode(ctx, id)
		if err != nil {
			return "", true, err
		}
		return n.AgentVersion, true, nil
	}
}

func (d dynamicSourceDeps) settingsService() *runtimesettings.Service {
	if d.runtimeSettings == nil {
		return nil
	}
	return d.runtimeSettings()
}

func startAfterResolver(deps dynamicSourceDeps) application.StartAfterResolver {
	return application.StartAfterResolver{
		Store:      deps.db,
		Conditions: deps.db,
		Runtime: func(nodeID string) (docker.Runtime, error) {
			return resolveNodeTransport(deps.runtime, deps.agentRegistry, runtimeNodeID(deps, nodeID))
		},
		DatabaseController: func(name string) string { return "database/" + name },
		DatabaseContainer:  database.ContainerName,
		Expand:             store.ExpandStartRefs,
	}
}

// brokerSettingsFor reads the broker image and port live; an empty image falls back to this build's own image.
func brokerSettingsFor(deps dynamicSourceDeps) application.BrokerSettings {
	return func(ctx context.Context) (string, int) {
		image, port := "", 18400
		if s := deps.settingsService(); s != nil {
			image = s.String(ctx, runtimesettings.KeyEgressBrokerImage)
			port = s.Int(ctx, runtimesettings.KeyEgressBrokerPort)
		}
		// A dev build has no published image, so it must be told one rather than pull a tag that is not there.
		if image == "" && strings.HasPrefix(version.Version, "v") {
			image = "ghcr.io/glincker/levelrail:" + version.ImageTag(version.Version)
		}
		return image, port
	}
}

// tlsLibrarySettings reads the live own certificates library switches for each ingress pass.
func (d dynamicSourceDeps) tlsLibrarySettings(ctx context.Context) ingressreconcile.TLSLibrarySettings {
	rs := d.settingsService()
	return ingressreconcile.TLSLibrarySettings{
		Enabled:      rs.Bool(ctx, runtimesettings.KeyTLSLibraryEnabled),
		SkipACME:     rs.Bool(ctx, runtimesettings.KeyTLSLibrarySkipACMEForCovered),
		OCSPStapling: rs.Bool(ctx, runtimesettings.KeyTLSLibraryOCSPStapling),
	}
}
