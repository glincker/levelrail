package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/peerbackup"
)

// registerSettingsRoutes registers the email, observability, DNS, vault, registries, static sites and firewall routes.
func (rt *Router) registerSettingsRoutes(mux *http.ServeMux) {
	// Deprecated: kept for the dashboard, CLI and scripts that predate email providers. Reads the primary provider plus sender identity, use /api/v1/settings/email/providers.
	mux.HandleFunc("GET /api/v1/settings/email", rt.requireAbility(AbilityRead, rt.handleGetEmailSettings))
	// Deprecated: writes the primary provider and the sender identity together. Use /api/v1/settings/email/providers for providers.
	mux.HandleFunc("PUT /api/v1/settings/email", rt.requireAbility(AbilityRoot, rt.handleUpdateEmailSettings))
	// One primary plus at most one backup. List and get are AbilityRead; every write, test and promote is AbilityRoot.
	mux.HandleFunc("GET /api/v1/settings/email/providers", rt.requireAbility(AbilityRead, rt.handleListEmailProviders))
	// Creates the primary, or the backup when a primary exists. Root: it stores credentials.
	mux.HandleFunc("POST /api/v1/settings/email/providers", rt.requireAbility(AbilityRoot, rt.handleCreateEmailProvider))
	mux.HandleFunc("GET /api/v1/settings/email/providers/{id}", rt.requireAbility(AbilityRead, rt.handleGetEmailProvider))
	// Replaces the provider fields; an empty credential keeps the stored value.
	mux.HandleFunc("PUT /api/v1/settings/email/providers/{id}", rt.requireAbility(AbilityRoot, rt.handleUpdateEmailProvider))
	// Refused for the primary while a backup exists.
	mux.HandleFunc("DELETE /api/v1/settings/email/providers/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteEmailProvider))
	// Root: sends one real message through that provider alone, with no failover.
	mux.HandleFunc("POST /api/v1/settings/email/providers/{id}/test", rt.requireAbility(AbilityRoot, rt.handleTestEmailProvider))
	// Swaps the primary and backup roles atomically, moving credentials with them.
	mux.HandleFunc("POST /api/v1/settings/email/providers/{id}/promote", rt.requireAbility(AbilityRoot, rt.handlePromoteEmailProvider))
	// Traffic export sinks: list and status are AbilityRead; every write and test is AbilityRoot. Credentials are write-only and come back as *_set booleans.
	mux.HandleFunc("GET /api/v1/settings/traffic-export/sinks", rt.requireAbility(AbilityRead, rt.handleListTrafficExportSinks))
	// Root: stores credentials. A new sink exports no visitor identity unless its fields list opts in.
	mux.HandleFunc("POST /api/v1/settings/traffic-export/sinks", rt.requireAbility(AbilityRoot, rt.handleCreateTrafficExportSink))
	mux.HandleFunc("GET /api/v1/settings/traffic-export/sinks/{id}", rt.requireAbility(AbilityRead, rt.handleGetTrafficExportSink))
	// Omitted fields and empty credentials keep the stored value; the kind cannot change.
	mux.HandleFunc("PUT /api/v1/settings/traffic-export/sinks/{id}", rt.requireAbility(AbilityRoot, rt.handleUpdateTrafficExportSink))
	mux.HandleFunc("DELETE /api/v1/settings/traffic-export/sinks/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteTrafficExportSink))
	// Root: sends one synthetic record through that sink alone; a failed delivery returns ok false with an error kind.
	mux.HandleFunc("POST /api/v1/settings/traffic-export/sinks/{id}/test", rt.requireAbility(AbilityRoot, rt.handleTestTrafficExportSink))
	// Last success, last error kind, queued and dropped counters per sink.
	mux.HandleFunc("GET /api/v1/settings/traffic-export/status", rt.requireAbility(AbilityRead, rt.handleTrafficExportStatus))
	// Root plus a fresh step-up and an enrolled authenticator: returns one stored credential, no-store, audited, never via MCP.
	mux.HandleFunc("POST /api/v1/settings/email/providers/{id}/secrets/{field}/reveal", rt.requireAbility(AbilityRoot, rt.handleRevealEmailSecret))
	// Root: a test send goes to any address, so it is not open to ordinary write tokens.
	mux.HandleFunc("GET /api/v1/settings/email/branding", rt.requireAbility(AbilityRead, rt.handleGetEmailBranding))
	mux.HandleFunc("PUT /api/v1/settings/email/branding", rt.requireAbility(AbilityRoot, rt.handleUpdateEmailBranding))
	mux.HandleFunc("POST /api/v1/settings/email/branding/preview", rt.requireAbility(AbilityRoot, rt.handlePreviewEmailBranding))
	mux.HandleFunc("POST /api/v1/settings/email/test", rt.requireAbility(AbilityRoot, rt.handleTestEmail))
	mux.HandleFunc("GET /api/v1/settings/email/status", rt.requireAbility(AbilityRead, rt.handleEmailStatus))
	mux.HandleFunc("GET /api/v1/settings/email/domain-check", rt.requireAbility(AbilityRoot, rt.handleEmailDomainCheck))
	mux.HandleFunc("GET /api/v1/settings/email/deliveries", rt.requireAbility(AbilityRoot, rt.handleListEmailDeliveries))
	mux.HandleFunc("GET /api/v1/settings/email/deliveries/{id}", rt.requireAbility(AbilityRoot, rt.handleGetEmailDelivery))

	// Dynamic DNS updater: the stored setting wins, env is only the default. Root for both, the target URL or token is write-only.
	mux.HandleFunc("GET /api/v1/settings/ddns", rt.requireAbility(AbilityRoot, rt.handleGetDDNS))
	mux.HandleFunc("PUT /api/v1/settings/ddns", rt.requireAbility(AbilityRoot, rt.handlePutDDNS))
	mux.HandleFunc("GET /api/v1/settings/ddns/status", rt.requireAbility(AbilityRoot, rt.handleDDNSStatus))

	// Observability settings: the external Grafana/dashboard link,
	// same precedent as email settings just above. GET is AbilityRead;
	// PUT is AbilityRoot, matching every other instance-level config row.
	mux.HandleFunc("GET /api/v1/settings/observability", rt.requireAbility(AbilityRead, rt.handleGetObservabilitySettings))
	mux.HandleFunc("PUT /api/v1/settings/observability", rt.requireAbility(AbilityRoot, rt.handleUpdateObservabilitySettings))

	// Cloudflare Tunnel (instance-level, one connection per control
	// plane): GET is AbilityRead; PUT/DELETE are AbilityRoot, matching
	// PUT /api/v1/settings/email's own tier for infrastructure config
	// that changes how this control plane is reachable.
	mux.HandleFunc("GET /api/v1/settings/cloudflare-tunnel", rt.requireAbility(AbilityRead, rt.handleGetCloudflareTunnelSettings))
	mux.HandleFunc("PUT /api/v1/settings/cloudflare-tunnel", rt.requireAbility(AbilityRoot, rt.handleUpdateCloudflareTunnelSettings))
	mux.HandleFunc("DELETE /api/v1/settings/cloudflare-tunnel", rt.requireAbility(AbilityRoot, rt.handleDisconnectCloudflareTunnel))
	// Requests a public hostname through Cloudflare and explains a failure; public addresses only.
	mux.HandleFunc("POST /api/v1/settings/cloudflare-tunnel/check", rt.requireAbility(AbilityRoot, rt.handleCheckCloudflareTunnelHostname))
	// The routes the connector logged, with recent origin errors. Root, as it names hostnames.
	mux.HandleFunc("GET /api/v1/settings/cloudflare-tunnel/routes", rt.requireAbility(AbilityRoot, rt.handleCloudflareTunnelRoutes))
	// Publishes an app through the tunnel: route, DNS record, app domain; dry run shows the path and changes.
	mux.HandleFunc("POST /api/v1/domains/publish", rt.requireAbility(AbilityWrite, rt.handlePublishThroughTunnel))
	// Removes only what publishing that hostname created.
	mux.HandleFunc("POST /api/v1/domains/unpublish", rt.requireAbility(AbilityWrite, rt.handleUnpublishFromTunnel))
	// Lists the hostnames published through the tunnel for one app.
	mux.HandleFunc("GET /api/v1/domains/published", rt.requireAbility(AbilityWrite, rt.handleListPublished))
	// Puts the dashboard on a public hostname through a tunnel; dry run lists the changes, applying needs step-up.
	mux.HandleFunc("POST /api/v1/settings/dashboard-tunnel", rt.requireAbility(AbilityRoot, rt.handleDashboardTunnel))
	// Connector output can name hostnames and origins, so it is Root, not Read.
	mux.HandleFunc("GET /api/v1/settings/cloudflare-tunnel/logs", rt.requireAbility(AbilityRoot, rt.handleCloudflareTunnelLogs))
	// Tailscale names this server's private addresses and can open it to the internet, so every route is AbilityRoot.
	mux.HandleFunc("GET /api/v1/settings/tailscale", rt.requireAbility(AbilityRoot, rt.handleGetTailscale))
	mux.HandleFunc("PUT /api/v1/settings/tailscale", rt.requireAbility(AbilityRoot, rt.handleUpdateTailscale))
	mux.HandleFunc("DELETE /api/v1/settings/tailscale", rt.requireAbility(AbilityRoot, rt.handleDisconnectTailscale))
	mux.HandleFunc("PUT /api/v1/settings/tailscale/serve", rt.requireAbility(AbilityRoot, rt.handleTailscaleServe))
	mux.HandleFunc("DELETE /api/v1/settings/tailscale/serve", rt.requireAbility(AbilityRoot, rt.handleTailscaleUnserve))
	mux.HandleFunc("GET /api/v1/settings/cloudflare-dns", rt.requireAbility(AbilityRead, rt.handleGetCloudflareDNSSettings))
	mux.HandleFunc("PUT /api/v1/settings/cloudflare-dns", rt.requireAbility(AbilityRoot, rt.handleUpdateCloudflareDNSSettings))
	mux.HandleFunc("DELETE /api/v1/settings/cloudflare-dns", rt.requireAbility(AbilityRoot, rt.handleDisconnectCloudflareDNS))
	// Route53 DNS-01: a second, independent ACME DNS-01 provider, same
	// tier as cloudflare-dns above.
	mux.HandleFunc("GET /api/v1/settings/route53-dns", rt.requireAbility(AbilityRead, rt.handleGetRoute53DNSSettings))
	mux.HandleFunc("PUT /api/v1/settings/route53-dns", rt.requireAbility(AbilityRoot, rt.handleUpdateRoute53DNSSettings))
	mux.HandleFunc("DELETE /api/v1/settings/route53-dns", rt.requireAbility(AbilityRoot, rt.handleDisconnectRoute53DNS))
	mux.HandleFunc("POST /api/v1/settings/route53-dns/test", rt.requireAbility(AbilityRoot, rt.handleTestRoute53DNS))
	mux.HandleFunc("GET /api/v1/settings/google-cloud-dns", rt.requireAbility(AbilityRead, rt.handleGetGoogleCloudDNSSettings))
	mux.HandleFunc("PUT /api/v1/settings/google-cloud-dns", rt.requireAbility(AbilityRoot, rt.handleUpdateGoogleCloudDNSSettings))
	mux.HandleFunc("DELETE /api/v1/settings/google-cloud-dns", rt.requireAbility(AbilityRoot, rt.handleDisconnectGoogleCloudDNS))
	mux.HandleFunc("POST /api/v1/settings/google-cloud-dns/test", rt.requireAbility(AbilityRoot, rt.handleTestGoogleCloudDNS))
	mux.HandleFunc("GET /api/v1/settings/dns-providers/{provider}", rt.requireAbility(AbilityRead, rt.handleGetDNSTokenProvider))
	mux.HandleFunc("PUT /api/v1/settings/dns-providers/{provider}", rt.requireAbility(AbilityRoot, rt.handleUpdateDNSTokenProvider))
	mux.HandleFunc("DELETE /api/v1/settings/dns-providers/{provider}", rt.requireAbility(AbilityRoot, rt.handleDisconnectDNSTokenProvider))
	mux.HandleFunc("POST /api/v1/settings/dns-providers/{provider}/test", rt.requireAbility(AbilityRoot, rt.handleTestDNSTokenProvider))

	// External HashiCorp Vault (instance-level, one connection per
	// control plane): same GET AbilityRead / PUT+DELETE AbilityRoot tier
	// as Cloudflare Tunnel above.
	mux.HandleFunc("GET /api/v1/settings/vault", rt.requireAbility(AbilityRead, rt.handleGetVaultSettings))
	mux.HandleFunc("PUT /api/v1/settings/vault", rt.requireAbility(AbilityRoot, rt.handleUpdateVaultSettings))
	mux.HandleFunc("POST /api/v1/settings/vault/rotate-credential", rt.requireAbility(AbilityRoot, rt.handleRotateVaultCredential))
	mux.HandleFunc("DELETE /api/v1/settings/vault", rt.requireAbility(AbilityRoot, rt.handleDisconnectVault))

	// Built-in container registry (instance-level, one registry per
	// control plane): GET is AbilityRead; PUT/DELETE are AbilityRoot,
	// matching PUT /api/v1/settings/cloudflare-tunnel's own tier for
	// infrastructure config that runs a system container and generates
	// credentials.
	mux.HandleFunc("GET /api/v1/settings/registry", rt.requireAbility(AbilityRead, rt.handleGetRegistrySettings))
	mux.HandleFunc("PUT /api/v1/settings/registry", rt.requireAbility(AbilityRoot, rt.handleUpdateRegistrySettings))
	mux.HandleFunc("DELETE /api/v1/settings/registry", rt.requireAbility(AbilityRoot, rt.handleDisableRegistry))

	// Built-in registry catalog (registry_catalog.go): read-only browsing
	// for the app-creation "existing image" step's repository/tag picker.
	// AbilityRead, same tier as the settings GET just above: no secret is
	// ever returned, the resolved password is only used server-side to
	// authenticate the upstream catalog query.
	mux.HandleFunc("GET /api/v1/registry/repositories", rt.requireAbility(AbilityRead, rt.handleListRegistryRepositories))
	mux.HandleFunc("GET /api/v1/registry/tags", rt.requireAbility(AbilityRead, rt.handleListRegistryTags))

	// Public Docker Hub search (dockerhub_search.go): the same picker's
	// third source, for a well-known public image that isn't in the
	// built-in registry or a connected credential. AbilityRead, same tier
	// as the built-in catalog just above: a read of a public,
	// unauthenticated upstream, proxied server-side only to avoid a
	// browser-to-hub.docker.com CORS call.
	mux.HandleFunc("POST /api/v1/git-providers/{provider}/validate", rt.requireAbility(AbilityRoot, rt.handleValidateGitProvider))
	mux.HandleFunc("GET /api/v1/dockerhub/search", rt.requireAbility(AbilityRead, rt.handleDockerHubSearch))
	mux.HandleFunc("GET /api/v1/dockerhub/repositories/{namespace}/{repo}/tags", rt.requireAbility(AbilityRead, rt.handleDockerHubTags))
	// Tag picker (dockerhub_tag_browse.go): saved token view for sensitive readers, anonymous otherwise; instance class like registry-credentials.
	mux.HandleFunc("GET /api/v1/registries/dockerhub/tags", rt.requireAbility(AbilityRead, rt.handleDockerHubTagBrowse))

	// Domains (centralized cross-app list, web/src/routes/domains):
	// every service_domains row, AbilityRead like GET /api/v1/apps,
	// no new ability tier: this is the same data DomainEditor already
	// exposes per-app, aggregated across every app in one read-only call.
	mux.HandleFunc("GET /api/v1/domains", rt.requireAbility(AbilityRead, rt.handleListDomains))
	mux.HandleFunc("GET /api/v1/domains/export", rt.requireAbility(AbilityRead, rt.handleDomainsExport))

	// Static sites (build.type: static): read-only
	// dashboard visibility for sites served directly by embedded Caddy
	// with no container, closing the gap flagged when static-site
	// support (migration 0015) first landed. AbilityRead, the same
	// passive-visibility boundary as handleListCertificates above: no
	// create/update/delete route exists yet because the backend has no
	// mutation path for a static site beyond internal/deploy.Pipeline's
	// own git-push-triggered write.
	mux.HandleFunc("GET /api/v1/static-sites", rt.requireAbility(AbilityRead, rt.handleListStaticSites))
	mux.HandleFunc("POST /api/v1/static-sites", rt.requireAbility(AbilityWrite, rt.idempotent(rt.handleCreateStaticSite)))
	mux.HandleFunc("GET /api/v1/static-sites/{name}", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetStaticSite))
	mux.HandleFunc("DELETE /api/v1/static-sites/{name}", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleDeleteStaticSite))
	mux.HandleFunc("POST /api/v1/static-sites/{name}/domains", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleAddStaticSiteDomain))
	mux.HandleFunc("GET /api/v1/static-sites/{name}/domains/{domain}/status", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleStaticSiteDomainStatus))
	mux.HandleFunc("GET /api/v1/static-sites/{name}/checks", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleStaticSiteChecks))
	// Static site traffic for 24h or 7d. Besides top_paths and top_404_paths (kept for old clients) it returns top_pages (page requests only, capped by APP_PAGES_TRAFFIC_TOP_N), assets {requests, bytes}, broken_links (404s on real links) and probe_requests (404s that look like scans).
	mux.HandleFunc("GET /api/v1/static-sites/{name}/hook", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetStaticSiteHook))
	mux.HandleFunc("POST /api/v1/static-sites/{name}/hook", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handlePutStaticSiteHook))
	mux.HandleFunc("DELETE /api/v1/static-sites/{name}/hook", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleDeleteStaticSiteHook))
	mux.HandleFunc("POST /api/v1/hooks/pages/{site}/{secret}", rt.handleStaticSiteHookTrigger)
	mux.HandleFunc("GET /api/v1/static-sites/{name}/deploy-tokens", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListSiteDeployTokens))
	mux.HandleFunc("POST /api/v1/static-sites/{name}/deploy-tokens", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleCreateSiteDeployToken))
	mux.HandleFunc("DELETE /api/v1/static-sites/{name}/deploy-tokens/{id}", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleRevokeSiteDeployToken))
	mux.HandleFunc("GET /api/v1/static-sites/{name}/settings", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetStaticSiteSettings))
	mux.HandleFunc("PATCH /api/v1/static-sites/{name}/settings", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handlePatchStaticSiteSettings))
	mux.HandleFunc("GET /api/v1/static-sites/{name}/notify", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetPagesNotify))
	mux.HandleFunc("PUT /api/v1/static-sites/{name}/notify", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handlePutPagesNotify))
	mux.HandleFunc("DELETE /api/v1/static-sites/{name}/notify", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleDeletePagesNotify))
	mux.HandleFunc("GET /api/v1/pages/presets", rt.requireAbility(AbilityRead, rt.handleListPagesPresets))
	mux.HandleFunc("GET /api/v1/static-sites/{name}/preset", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetStaticSitePreset))
	mux.HandleFunc("PUT /api/v1/static-sites/{name}/preset", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handlePutStaticSitePreset))
	mux.HandleFunc("GET /api/v1/static-sites/{name}/rules", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetStaticSiteRules))
	mux.HandleFunc("PUT /api/v1/static-sites/{name}/rules", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handlePutStaticSiteRules))
	mux.HandleFunc("GET /api/v1/static-sites/{name}/deploys", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListStaticSiteDeploys))
	mux.HandleFunc("GET /api/v1/static-sites/{name}/previews", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListStaticSitePreviews))
	mux.HandleFunc("GET /api/v1/static-sites/{name}/deploys/{deployId}/log", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleStaticSiteDeployLog))
	mux.HandleFunc("GET /api/v1/pages/{site}/deploys/{deployId}/logs", rt.requireAbilityForResource(AbilityReadSensitive, pagesResourceFromPath, rt.handlePagesDeployLogs))
	mux.HandleFunc("GET /api/v1/static-sites/{name}/deploys/{deployId}/log/stream", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.withStreamReauth(appResourceFromPath, rt.handleStaticSiteDeployLogStream)))
	mux.HandleFunc("POST /api/v1/static-sites/{name}/deploys/{deployId}/promote", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.idempotent(rt.handlePromoteStaticSiteDeploy)))
	mux.HandleFunc("GET /api/v1/static-sites/{name}/submissions", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleListStaticSiteSubmissions))
	mux.HandleFunc("DELETE /api/v1/static-sites/{name}/submissions/{form}/{id}", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleDeleteStaticSiteSubmission))
	mux.HandleFunc("GET /api/v1/static-sites/{name}/traffic", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleStaticSiteTraffic))
	mux.HandleFunc("GET /api/v1/static-sites/{name}/analytics", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleStaticSiteAnalytics))
	mux.HandleFunc("GET /api/v1/apps/{name}/static-routes", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetStaticRoutes))
	mux.HandleFunc("POST /api/v1/apps/{name}/static-routes/test", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleTestStaticRoutes))
	mux.HandleFunc("POST /api/v1/apps/{name}/static-routes/lint", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleLintStaticRoutes))

	// Backup targets (connected S3-compatible buckets a database backup
	// can be uploaded to). Create and delete need AbilityWriteSensitive:
	// create because its request body carries live bucket credentials,
	// delete because it gates access to the same. List/get are ordinary
	// AbilityRead, the same boundary handleListCertificates/
	// handleListStaticSites already draw between visibility and mutation.
	mux.HandleFunc("GET /api/v1/backup-targets", rt.requireAbility(AbilityRead, rt.handleListBackupTargets))
	mux.HandleFunc("POST /api/v1/backup-targets", rt.requireAbility(AbilityWriteSensitive, rt.handleCreateBackupTarget))
	mux.HandleFunc("GET /api/v1/backup-targets/field-descriptors", rt.requireAbility(AbilityRead, rt.handleGetBackupTargetFields))
	mux.HandleFunc("GET /api/v1/backup-targets/local-status", rt.requireAbility(AbilityRead, rt.handleLocalBackupStatus))
	mux.HandleFunc("GET /api/v1/field-descriptors/{resource}", rt.requireAbility(AbilityRead, rt.handleGetFieldDescriptors))
	mux.HandleFunc("POST /api/v1/backup-targets/check", rt.requireAbility(AbilityWriteSensitive, rt.handleCheckBackupTarget))
	mux.HandleFunc("POST /api/v1/backup-targets/sftp-host-key", rt.requireAbility(AbilityWriteSensitive, rt.handleScanSFTPHostKey))
	mux.HandleFunc("POST /api/v1/backup-targets/cloud/connect", rt.requireAbility(AbilityWriteSensitive, rt.handleStartCloudConnect))
	mux.HandleFunc("POST /api/v1/backup-targets/cloud/connect/{session}", rt.requireAbility(AbilityWriteSensitive, rt.handleFinishCloudConnect))
	mux.HandleFunc("GET /api/v1/backup-targets/{id}", rt.requireAbility(AbilityRead, rt.handleGetBackupTarget))
	mux.HandleFunc("PUT /api/v1/backup-targets/{id}", rt.requireAbility(AbilityWriteSensitive, rt.handleUpdateBackupTarget))
	mux.HandleFunc("DELETE /api/v1/backup-targets/{id}", rt.requireAbility(AbilityWriteSensitive, rt.handleDeleteBackupTarget))
	mux.HandleFunc("POST /api/v1/backup-targets/{id}/move", rt.requireAbility(AbilityRoot, rt.handleMoveBackupTarget))
	// Pairs with another instance using its code and saves it as an encrypted backup target.
	mux.HandleFunc("POST /api/v1/backup-targets/pair-peer", rt.requireAbility(AbilityWriteSensitive, rt.handlePairPeerBackupTarget))
	// Creates a single use, expiring code that lets another instance store backups here. Root only.
	mux.HandleFunc("POST /api/v1/peer-backups/codes", rt.requireAbility(AbilityRoot, rt.handleCreatePeerBackupCode))
	// Lists the instances allowed to store backups here.
	mux.HandleFunc("GET /api/v1/peer-backups/clients", rt.requireAbility(AbilityRoot, rt.handleListPeerBackupClients))
	// Revokes an instance's storage credential; files it stored are kept.
	mux.HandleFunc("DELETE /api/v1/peer-backups/clients/{id}", rt.requireAbility(AbilityRoot, rt.handleDeletePeerBackupClient))
	// Trades a pairing code for a storage only credential. Unauthenticated, rate limited per IP.
	mux.HandleFunc("POST /api/v1/peer-backups/pair", rt.handleRedeemPeerBackupCode)
	// Not an API route for users: peers authenticate with their own basic auth credential.
	mux.Handle(peerbackup.Prefix, http.HandlerFunc(rt.handlePeerBackupFiles))
	mux.HandleFunc("GET /api/v1/backup-targets/{id}/encryption", rt.requireAbility(AbilityRead, rt.handleGetBackupTargetEncryption))
	mux.HandleFunc("PUT /api/v1/backup-targets/{id}/encryption", rt.requireAbility(AbilityRoot, rt.handleSetBackupTargetEncryption))
	mux.HandleFunc("PUT /api/v1/backup-targets/{id}/incremental-volumes", rt.requireAbility(AbilityWriteSensitive, rt.handleSetBackupTargetIncremental))
	mux.HandleFunc("POST /api/v1/backup-targets/{id}/probe", rt.requireAbility(AbilityWriteSensitive, rt.handleProbeBackupTarget))
	mux.HandleFunc("POST /api/v1/backup-targets/{id}/drill", rt.requireAbility(AbilityWriteSensitive, rt.handleDrillBackupTarget))
	mux.HandleFunc("POST /api/v1/backup-targets/{id}/test", rt.requireAbility(AbilityWriteSensitive, rt.handleTestBackupTarget))
	// Second-destination copies: choosing where backups are mirrored is a sensitive write, listing is a read.
	mux.HandleFunc("GET /api/v1/backups/copy-settings", rt.requireAbility(AbilityRead, rt.handleGetBackupCopySettings))
	mux.HandleFunc("PUT /api/v1/backups/copy-settings", rt.requireAbility(AbilityWriteSensitive, rt.handleSetBackupCopySettings))
	mux.HandleFunc("GET /api/v1/backups/copies", rt.requireAbility(AbilityRead, rt.handleListBackupCopies))

	// Registry credentials (registry_credentials.go): same ability tiers
	// as backup targets just above, same reasoning (POST/PUT/DELETE
	// handle live pull credentials).
	mux.HandleFunc("GET /api/v1/registry-credentials", rt.requireAbility(AbilityRead, rt.handleListRegistryCredentials))
	mux.HandleFunc("POST /api/v1/registry-credentials", rt.requireAbility(AbilityWriteSensitive, rt.handleCreateRegistryCredential))
	mux.HandleFunc("GET /api/v1/registry-credentials/{id}", rt.requireAbility(AbilityRead, rt.handleGetRegistryCredential))
	mux.HandleFunc("PUT /api/v1/registry-credentials/{id}", rt.requireAbility(AbilityWriteSensitive, rt.handleUpdateRegistryCredential))
	mux.HandleFunc("DELETE /api/v1/registry-credentials/{id}", rt.requireAbility(AbilityWriteSensitive, rt.handleDeleteRegistryCredential))
	mux.HandleFunc("POST /api/v1/registry-credentials/{id}/test", rt.requireAbility(AbilityWriteSensitive, rt.handleTestRegistryCredential))
	mux.HandleFunc("GET /api/v1/registry-credentials/{id}/usage", rt.requireAbility(AbilityRead, rt.handleRegistryCredentialUsage))
	mux.HandleFunc("POST /api/v1/registry-credentials/presets/test", rt.requireAbility(AbilityWriteSensitive, rt.handleTestRegistryPreset))
	mux.HandleFunc("POST /api/v1/registry-credentials/{id}/refresh", rt.requireAbility(AbilityWriteSensitive, rt.handleRefreshRegistryCredential))
	mux.HandleFunc("POST /api/v1/registry-credentials/test", rt.requireAbility(AbilityWriteSensitive, rt.handleProbeRegistryCredential))
	mux.HandleFunc("POST /api/v1/registry-credentials/dockerhub/test", rt.requireAbility(AbilityWriteSensitive, rt.handleProbeDockerHub))
	mux.HandleFunc("GET /api/v1/registry-credentials/{id}/limits", rt.requireAbility(AbilityReadSensitive, rt.handleDockerHubLimits))
	mux.HandleFunc("GET /api/v1/registry-credentials/{id}/dockerhub", rt.requireAbility(AbilityReadSensitive, rt.handleDockerHubStatus))
	mux.HandleFunc("GET /api/v1/registry-vendors", rt.requireAbility(AbilityRead, rt.handleListRegistryVendors))
	// Private package registries for builds: secrets mounted into
	// Dockerfile builds, never returned by any route.
	mux.HandleFunc("GET /api/v1/package-registries", rt.requireAbility(AbilityRead, rt.handleListPackageRegistries))
	mux.HandleFunc("POST /api/v1/package-registries", rt.requireAbility(AbilityWriteSensitive, rt.handleCreatePackageRegistry))
	mux.HandleFunc("DELETE /api/v1/package-registries/{id}", rt.requireAbility(AbilityWriteSensitive, rt.handleDeletePackageRegistry))
	mux.HandleFunc("POST /api/v1/package-registries/{id}/test", rt.requireAbility(AbilityWriteSensitive, rt.handleTestPackageRegistry))

	// Network shares (network_shares.go): an NFS/CIFS export mountable
	// as a Docker local-driver volume. Same ability tiers as registry
	// credentials just above: POST/PUT/DELETE handle a live CIFS
	// password, test is a read-only reachability dial.
	mux.HandleFunc("GET /api/v1/network-shares", rt.requireAbility(AbilityRead, rt.handleListNetworkShares))
	mux.HandleFunc("POST /api/v1/network-shares", rt.requireAbility(AbilityWriteSensitive, rt.handleCreateNetworkShare))
	mux.HandleFunc("GET /api/v1/network-shares/discover", rt.requireAbility(AbilityRoot, rt.handleNASDiscoverPlan))
	mux.HandleFunc("POST /api/v1/network-shares/discover", rt.requireAbility(AbilityRoot, rt.handleNASDiscover))
	mux.HandleFunc("GET /api/v1/network-shares/{id}", rt.requireAbility(AbilityRead, rt.handleGetNetworkShare))
	mux.HandleFunc("PUT /api/v1/network-shares/{id}", rt.requireAbility(AbilityWriteSensitive, rt.handleUpdateNetworkShare))
	mux.HandleFunc("DELETE /api/v1/network-shares/{id}", rt.requireAbility(AbilityWriteSensitive, rt.handleDeleteNetworkShare))
	mux.HandleFunc("POST /api/v1/network-shares/{id}/test", rt.requireAbility(AbilityRead, rt.handleTestNetworkShare))
	// NAS health over SNMPv3 (nas_snmp.go). Root for changes: they point the control plane at an address and take live passwords.

	// Lists NAS hosts monitored over SNMPv3, never their passwords.
	mux.HandleFunc("GET /api/v1/nas/snmp", rt.requireAbility(AbilityRead, rt.handleListNASSNMP))
	// Adds or updates a host's SNMPv3 monitoring; blank passwords keep the stored ones.
	mux.HandleFunc("PUT /api/v1/nas/snmp", rt.requireAbility(AbilityRoot, rt.handleSaveNASSNMP))
	// Stops monitoring a host and removes its stored passwords.
	mux.HandleFunc("DELETE /api/v1/nas/snmp", rt.requireAbility(AbilityRoot, rt.handleDeleteNASSNMP))
	// Reads a NAS's disk, volume and temperature health now.
	mux.HandleFunc("GET /api/v1/nas/snmp/health", rt.requireAbility(AbilityRead, rt.handleNASHealth))
	// Lists the scheduled health readings of a NAS, newest first.
	mux.HandleFunc("GET /api/v1/nas/snmp/history", rt.requireAbility(AbilityRead, rt.handleNASHistory))
	// Network shares attached to an app (app_shares.go), with the last mount status.
	mux.HandleFunc("GET /api/v1/apps/{name}/shares", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListAppShares))
	// Replace the app's attached shares. Sensitive: shares are instance-wide and may carry a password.
	mux.HandleFunc("PUT /api/v1/apps/{name}/shares", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.requireAbility(AbilityWriteSensitive, rt.handleSetAppShares)))
	// Mount the app's shares on its node now and record whether each one works.
	mux.HandleFunc("POST /api/v1/apps/{name}/shares/check", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.requireAbility(AbilityWriteSensitive, rt.handleCheckAppShares)))

	// Firewall rules (firewall_rules.go): declarative host firewall
	// rules internal/reconcile/firewall converges onto ufw.
	// AbilityWriteSensitive for create/delete, same tier as a backup
	// target: a rule here changes what inbound traffic this host
	// accepts. List is ordinary AbilityRead.
	mux.HandleFunc("GET /api/v1/firewall-rules", rt.requireAbility(AbilityRead, rt.handleListFirewallRules))
	mux.HandleFunc("POST /api/v1/firewall-rules", rt.requireAbility(AbilityWriteSensitive, rt.handleCreateFirewallRule))
	mux.HandleFunc("DELETE /api/v1/firewall-rules/{id}", rt.requireAbility(AbilityWriteSensitive, rt.handleDeleteFirewallRule))
	mux.HandleFunc("GET /api/v1/firewall/host", rt.requireAbility(AbilityRead, rt.handleHostFirewallStatus))
	mux.HandleFunc("POST /api/v1/firewall/host/enable", rt.requireAbility(AbilityRoot, rt.handleEnableHostFirewall))
	mux.HandleFunc("POST /api/v1/firewall/host/disable", rt.requireAbility(AbilityRoot, rt.handleDisableHostFirewall))

	// What protects this install: web firewall, host firewall and whether visitor addresses can be trusted.
	mux.HandleFunc("GET /api/v1/firewall/protection", rt.requireAbility(AbilityRead, rt.handleFirewallProtection))
	// Exposure audit (exposure.go): read-only list of published container
	// ports and how reachable each is; preview is a pure computation.
	// Restricting and unrestricting change the host's DOCKER-USER chain,
	// so they are AbilityRoot like the ufw switch above.
	mux.HandleFunc("GET /api/v1/firewall/exposure", rt.requireAbility(AbilityRead, rt.handleExposureReport))
	mux.HandleFunc("POST /api/v1/firewall/exposure/preview", rt.requireAbility(AbilityRoot, rt.handleExposurePreview))
	mux.HandleFunc("PUT /api/v1/firewall/exposure/restrictions/{protocol}/{port}", rt.requireAbility(AbilityRoot, rt.handleExposureRestrict))
	mux.HandleFunc("DELETE /api/v1/firewall/exposure/restrictions/{protocol}/{port}", rt.requireAbility(AbilityRoot, rt.handleExposureUnrestrict))
	mux.HandleFunc("POST /api/v1/firewall/exposure/restrictions/{protocol}/{port}/confirm", rt.requireAbility(AbilityRoot, rt.handleExposureConfirm))

	// Registry credential browsing (registry_catalog.go): repository/tag
	// lookup for a stored external credential, the same generic catalog
	// client GET /api/v1/registry/repositories and /api/v1/registry/tags
	// use above for the built-in registry. AbilityReadSensitive, the same
	// tier GET /api/v1/git-providers and the github-app/gitlab-app/
	// bitbucket-app repo-browsing routes below use: read-only, but only
	// works because a stored credential's secret is resolved server-side.
	mux.HandleFunc("GET /api/v1/registry-credentials/{id}/repositories", rt.requireAbility(AbilityReadSensitive, rt.handleListRegistryCredentialRepositories))
	mux.HandleFunc("GET /api/v1/registry-credentials/{id}/tags", rt.requireAbility(AbilityReadSensitive, rt.handleListRegistryCredentialTags))
}
