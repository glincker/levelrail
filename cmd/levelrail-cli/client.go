package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/version"
)

// Client and the wire types are aliases of internal/apiclient; every call dispatches there.
type (
	Client                            = apiclient.Client
	appResource                       = apiclient.AppResource
	publishedPort                     = apiclient.PublishedPort
	deployTriggerResult               = apiclient.DeployTriggerResult
	deployApprovalResource            = apiclient.DeployApprovalResource
	deployApprovalDecisionResult      = apiclient.DeployApprovalDecisionResult
	serviceResources                  = apiclient.ServiceResources
	serviceProbe                      = apiclient.ServiceProbe
	serviceHealth                     = apiclient.ServiceHealth
	appHealthResource                 = apiclient.AppHealthResource
	appHealthScoreResource            = apiclient.AppHealthScoreResource
	appHealthScoreCategory            = apiclient.AppHealthScoreCategory
	healthDiscoveryResponse           = apiclient.HealthDiscoveryResponse
	healthDiscoveryAttempt            = apiclient.HealthDiscoveryAttempt
	serviceHooks                      = apiclient.ServiceHooks
	buildTriggerRequest               = apiclient.BuildTriggerRequest
	buildTriggerRequestBuild          = apiclient.BuildTriggerRequestBuild
	buildTriggerResponse              = apiclient.BuildTriggerResponse
	conditionResource                 = apiclient.ConditionResource
	deployStepEvent                   = apiclient.DeployStepEvent
	failedDeployResource              = apiclient.FailedDeployResource
	deployAttemptResource             = apiclient.DeployAttemptResource
	networkResource                   = apiclient.NetworkResource
	logEntryResource                  = apiclient.LogEntryResource
	logStreamEntry                    = apiclient.LogStreamEntry
	appMetricsResource                = apiclient.AppMetricsResource
	appResourceUsageResource          = apiclient.AppResourceUsageResource
	appMetricsSummary                 = apiclient.AppMetricsSummary
	metricPointResource               = apiclient.MetricPointResource
	nodeMetricsResource               = apiclient.NodeMetricsResource
	execRequest                       = apiclient.ExecRequest
	execResponse                      = apiclient.ExecResponse
	domainResource                    = apiclient.DomainResource
	cloudflareDNSResource             = apiclient.CloudflareDNSResource
	updateCloudflareDNSRequest        = apiclient.UpdateCloudflareDNSRequest
	route53DNSResource                = apiclient.Route53DNSResource
	updateRoute53DNSRequest           = apiclient.UpdateRoute53DNSRequest
	googleCloudDNSResource            = apiclient.GoogleCloudDNSResource
	updateGoogleCloudDNSRequest       = apiclient.UpdateGoogleCloudDNSRequest
	googleCloudDNSTestResult          = apiclient.GoogleCloudDNSTestResult
	cloudflareTunnelResource          = apiclient.CloudflareTunnelResource
	cloudflareTunnelLogsResource      = apiclient.CloudflareTunnelLogsResource
	updateCloudflareTunnelRequest     = apiclient.UpdateCloudflareTunnelRequest
	vaultSettingsResource             = apiclient.VaultSettingsResource
	updateVaultSettingsRequest        = apiclient.UpdateVaultSettingsRequest
	appVaultEnvRef                    = apiclient.AppVaultEnvRef
	appEgressAllow                    = apiclient.AppEgressAllow
	appEgressPolicyResource           = apiclient.AppEgressPolicyResource
	setAppEgressPolicyRequest         = apiclient.SetAppEgressPolicyRequest
	appPreviewEnvOverride             = apiclient.AppPreviewEnvOverride
	appBranchEnvOverride              = apiclient.AppBranchEnvOverride
	prPreviewEnvOverride              = apiclient.PRPreviewEnvOverride
	registrySettingsResource          = apiclient.RegistrySettingsResource
	updateRegistrySettingsRequest     = apiclient.UpdateRegistrySettingsRequest
	registryRepositoriesResource      = apiclient.RegistryRepositoriesResource
	registryTagsResource              = apiclient.RegistryTagsResource
	domainBasicAuthResource           = apiclient.DomainBasicAuthResource
	setDomainBasicAuthRequest         = apiclient.SetDomainBasicAuthRequest
	domainMaintenanceResource         = apiclient.DomainMaintenanceResource
	domainTLSCertResource             = apiclient.DomainTLSCertResource
	setDomainTLSCertRequest           = apiclient.SetDomainTLSCertRequest
	domainWAFResource                 = apiclient.DomainWAFResource
	setDomainWAFRequest               = apiclient.SetDomainWAFRequest
	domainAuthGateResource            = apiclient.DomainAuthGateResource
	setDomainAuthGateRequest          = apiclient.SetDomainAuthGateRequest
	domainLimitsResource              = apiclient.DomainLimitsResource
	setDomainLimitsRequest            = apiclient.SetDomainLimitsRequest
	domainTuningResource              = apiclient.DomainTuningResource
	setDomainTuningRequest            = apiclient.SetDomainTuningRequest
	authGateRule                      = apiclient.AuthGateRule
	authGateEventsResponse            = apiclient.AuthGateEventsResponse
	apiAuthGateEvent                  = apiclient.AuthGateEvent
	domainRedirectResource            = apiclient.DomainRedirectResource
	setDomainRedirectRequest          = apiclient.SetDomainRedirectRequest
	domainErrorPagesResource          = apiclient.DomainErrorPagesResource
	domainErrorPageEntry              = apiclient.DomainErrorPageEntry
	setDomainErrorPageRequest         = apiclient.SetDomainErrorPageRequest
	domainCheckResource               = apiclient.DomainCheckResource
	cloneAppRequest                   = apiclient.CloneAppRequest
	imageResource                     = apiclient.ImageResource
	backupHistoryResource             = apiclient.BackupHistoryResource
	backupVerificationResource        = apiclient.BackupVerificationResource
	restoreHistoryResource            = apiclient.RestoreHistoryResource
	sessionInfoResource               = apiclient.SessionInfoResource
	whoamiResource                    = apiclient.WhoamiResource
	sessionLinkResource               = apiclient.SessionLinkResource
	databaseResource                  = apiclient.DatabaseResource
	databaseEngineResource            = apiclient.DatabaseEngineResource
	setDatabaseResourcesRequest       = apiclient.SetDatabaseResourcesRequest
	databasePublicAccessResource      = apiclient.DatabasePublicAccessResource
	setDatabasePublicAccessRequest    = apiclient.SetDatabasePublicAccessRequest
	slowQueryEntryResource            = apiclient.SlowQueryEntryResource
	composeDeployResult               = apiclient.ComposeDeployResult
	apiError                          = apiclient.APIError
	deployTriggerRequest              = apiclient.DeployTriggerRequest
	triggerBackupRequest              = apiclient.TriggerBackupRequest
	backupScheduleResource            = apiclient.BackupScheduleResource
	setBackupScheduleRequest          = apiclient.SetBackupScheduleRequest
	triggerRestoreRequest             = apiclient.TriggerRestoreRequest
	pitrStatusResource                = apiclient.PITRStatusResource
	baseBackupHistoryResource         = apiclient.BaseBackupHistoryResource
	triggerBaseBackupRequest          = apiclient.TriggerBaseBackupRequest
	pitrRestoreHistoryResource        = apiclient.PITRRestoreHistoryResource
	triggerPITRRestoreRequest         = apiclient.TriggerPITRRestoreRequest
	appVolumeResource                 = apiclient.AppVolumeResource
	setAppVolumesRequest              = apiclient.SetAppVolumesRequest
	setAppVolumesResponse             = apiclient.SetAppVolumesResponse
	appVolumeMoveResource             = apiclient.AppVolumeMoveResource
	appVolumeMoveStepResource         = apiclient.AppVolumeMoveStepResource
	appBindMountResource              = apiclient.AppBindMountResource
	volumeBackupScheduleResource      = apiclient.VolumeBackupScheduleResource
	setVolumeBackupScheduleRequest    = apiclient.SetVolumeBackupScheduleRequest
	cloneRestoreResource              = apiclient.CloneRestoreResource
	restoreVerificationResource       = apiclient.RestoreVerificationResource
	volumeRestoreVerificationResource = apiclient.VolumeRestoreVerificationResource
	triggerCloneRestoreRequest        = apiclient.TriggerCloneRestoreRequest
	volumeCloneRestoreResource        = apiclient.VolumeCloneRestoreResource
	triggerVolumeCloneRestoreRequest  = apiclient.TriggerVolumeCloneRestoreRequest
	setAppDatabaseRequest             = apiclient.SetAppDatabaseRequest
	appDatabaseResource               = apiclient.AppDatabaseResource
	createAppConnectionRequest        = apiclient.CreateAppConnectionRequest
	appConnectionResource             = apiclient.AppConnectionResource
	connectableDatabaseResource       = apiclient.ConnectableDatabaseResource
	appStatusSummary                  = apiclient.AppStatusSummary
	appGroupResource                  = apiclient.AppGroupResource
	hookRunResource                   = apiclient.HookRunResource
	appHookRunsResource               = apiclient.AppHookRunsResource
	deploySpecServiceBuild            = apiclient.DeploySpecServiceBuild
	deploySpecServiceEnv              = apiclient.DeploySpecServiceEnv
	deploySpecService                 = apiclient.DeploySpecService
	deploySpecServiceHooks            = apiclient.DeploySpecServiceHooks
	deploySpecRequest                 = apiclient.DeploySpecRequest
	deploySpecServiceResult           = apiclient.DeploySpecServiceResult
	deploySpecResult                  = apiclient.DeploySpecResult
	diagnosisResource                 = apiclient.DiagnosisResource
	diagnosisSignal                   = apiclient.DiagnosisSignal
	resourceRecommendationResource    = apiclient.ResourceRecommendationResource
	dimensionRecommendationResource   = apiclient.DimensionRecommendationResource
	costEstimateResource              = apiclient.CostEstimateResource
	costEstimateProviderResource      = apiclient.CostEstimateProviderResource

	backupTargetResource            = apiclient.BackupTargetResource
	createBackupTargetRequest       = apiclient.CreateBackupTargetRequest
	updateBackupTargetRequest       = apiclient.UpdateBackupTargetRequest
	registryCredentialResource      = apiclient.RegistryCredentialResource
	createRegistryCredentialRequest = apiclient.CreateRegistryCredentialRequest
	updateRegistryCredentialRequest = apiclient.UpdateRegistryCredentialRequest
	networkDiscoverResource         = apiclient.NetworkDiscoverResource
	networkShareResource            = apiclient.NetworkShareResource
	createNetworkShareRequest       = apiclient.CreateNetworkShareRequest
	updateNetworkShareRequest       = apiclient.UpdateNetworkShareRequest
	networkTopologyResource         = apiclient.NetworkTopologyResource
	networkTopologyNodeResource     = apiclient.NetworkTopologyNodeResource
	networkTopologyAppResource      = apiclient.NetworkTopologyAppResource
	networkTopologyDatabaseResource = apiclient.NetworkTopologyDatabaseResource
	networkProxyResource            = apiclient.NetworkProxyResource
	networkProxyDomainResource      = apiclient.NetworkProxyDomainResource
	projectTopologyResource         = apiclient.ProjectTopologyResource
	projectTopologyNodeResource     = apiclient.ProjectTopologyNodeResource
	projectTopologyNodeStatus       = apiclient.ProjectTopologyNodeStatus
	projectTopologyEdgeResource     = apiclient.ProjectTopologyEdgeResource
	firewallRuleResource            = apiclient.FirewallRuleResource
	hostFirewallResource            = apiclient.HostFirewallResource
	apiclientHostFirewallPort       = apiclient.HostFirewallPort
	createFirewallRuleRequest       = apiclient.CreateFirewallRuleRequest
	appStreamResource               = apiclient.AppStreamResource
	createAppStreamRequest          = apiclient.CreateAppStreamRequest

	notificationChannelResource      = apiclient.NotificationChannelResource
	createNotificationChannelRequest = apiclient.CreateNotificationChannelRequest
	updateNotificationChannelRequest = apiclient.UpdateNotificationChannelRequest
	testNotificationChannelRequest   = apiclient.TestNotificationChannelRequest
	notificationDeliveryResource     = apiclient.NotificationDeliveryResource
	pushSubscriptionResource         = apiclient.PushSubscriptionResource
	logDrainResource                 = apiclient.LogDrainResource
	setLogDrainRequest               = apiclient.SetLogDrainRequest

	scheduledTaskResource = apiclient.ScheduledTaskResource
	scheduledTaskRequest  = apiclient.ScheduledTaskRequest
	jobRunResource        = apiclient.JobRunResource

	alertRuleResource      = apiclient.AlertRuleResource
	createAlertRuleRequest = apiclient.CreateAlertRuleRequest
	updateAlertRuleRequest = apiclient.UpdateAlertRuleRequest

	deployNotifyTargetResource      = apiclient.DeployNotifyTargetResource
	createDeployNotifyTargetRequest = apiclient.CreateDeployNotifyTargetRequest

	featureFlagResource  = apiclient.FeatureFlagResource
	featureFlagRequest   = apiclient.FeatureFlagRequest
	evaluateFlagResource = apiclient.EvaluateFlagResource
	featureFlagRule      = apiclient.FeatureFlagRule

	systemStatusResource        = apiclient.SystemStatusResource
	doctorCheckResource         = apiclient.DoctorCheckResource
	systemDoctorResource        = apiclient.SystemDoctorResource
	openAPISpecResource         = apiclient.OpenAPISpecResource
	openAPIRouteResource        = apiclient.OpenAPIRouteResource
	containerResource           = apiclient.ContainerResource
	containerPortResource       = apiclient.ContainerPortResource
	updatesResource             = apiclient.UpdatesResource
	updatePreflight             = apiclient.UpdatePreflight
	releaseHistory              = apiclient.ReleaseHistory
	upgradeHistory              = apiclient.UpgradeHistory
	serverReadiness             = apiclient.ServerReadiness
	upgradeHistoryEntry         = apiclient.UpgradeHistoryItem
	releaseHistoryItem          = apiclient.ReleaseHistoryItem
	rollbackPlan                = apiclient.RollbackPlan
	changelogResource           = apiclient.ChangelogResource
	changelogEntryResource      = apiclient.ChangelogEntryResource
	nodeResource                = apiclient.NodeResource
	setNodeFailureDomainReq     = apiclient.SetNodeFailureDomainRequest
	setNodeWorkloadsRequest     = apiclient.SetNodeWorkloadsRequest
	createNodeJoinTokenResponse = apiclient.CreateNodeJoinTokenResponse
	drainNodeResponse           = apiclient.DrainNodeResponse
	nodePatchStatusResource     = apiclient.NodePatchStatusResource
	nodeStatusEventResource     = apiclient.NodeStatusEventResource
	nodeAlertStatusResource     = apiclient.NodeAlertStatusResource
	meshStatusResource          = apiclient.MeshStatusResource
	meshPeerResource            = apiclient.MeshPeerResource
	meshRotationResource        = apiclient.MeshRotationResource
	rotateKeyResponse           = apiclient.RotateKeyResponse
	rejoinMeshResponse          = apiclient.RejoinMeshResponse

	nodeProviderResource             = apiclient.NodeProviderResource
	nodeProviderTestResult           = apiclient.NodeProviderTestResult
	nodeProviderRegionResource       = apiclient.NodeProviderRegionResource
	nodeProviderSizeResource         = apiclient.NodeProviderSizeResource
	nodeProvisionResource            = apiclient.NodeProvisionResource
	setNodeProviderCredentialRequest = apiclient.SetNodeProviderCredentialRequest
	createNodeProvisionRequest       = apiclient.CreateNodeProvisionRequest

	sshNodeProvisionResource          = apiclient.SSHNodeProvisionResource
	createSSHNodeProvisionAuthRequest = apiclient.SSHNodeProvisionAuthRequest
	createSSHNodeProvisionRequest     = apiclient.CreateSSHNodeProvisionRequest
	sshProvisionPreflightRequest      = apiclient.SSHProvisionPreflightRequest
	sshProvisionPreflight             = apiclient.SSHProvisionPreflight

	organizationResource             = apiclient.OrganizationResource
	createOrganizationRequest        = apiclient.CreateOrganizationRequest
	projectResource                  = apiclient.ProjectResource
	projectRestartResponse           = apiclient.ProjectRestartResponse
	createProjectRequest             = apiclient.CreateProjectRequest
	projectLifecycleResult           = apiclient.ProjectLifecycleResult
	setProjectOrganizationRequest    = apiclient.SetProjectOrganizationRequest
	setAppProjectRequest             = apiclient.SetAppProjectRequest
	setAppNodeRequest                = apiclient.SetAppNodeRequest
	moveAppWithVolumesRequest        = apiclient.MoveAppWithVolumesRequest
	setDatabaseProjectRequest        = apiclient.SetDatabaseProjectRequest
	environmentResource              = apiclient.EnvironmentResource
	createEnvironmentRequest         = apiclient.CreateEnvironmentRequest
	updateEnvironmentRequest         = apiclient.UpdateEnvironmentRequest
	setAppEnvironmentRequest         = apiclient.SetAppEnvironmentRequest
	environmentClonePreviewResource  = apiclient.EnvironmentClonePreviewResource
	environmentCloneAppPreview       = apiclient.EnvironmentCloneAppPreview
	environmentCloneRequest          = apiclient.EnvironmentCloneRequest
	environmentCloneAppInput         = apiclient.EnvironmentCloneAppInput
	environmentCloneResultResource   = apiclient.EnvironmentCloneResultResource
	environmentEnvEntryResource      = apiclient.EnvironmentEnvEntryResource
	environmentEnvDiffEntry          = apiclient.EnvironmentEnvDiffEntry
	environmentCompareSide           = apiclient.EnvironmentCompareSide
	environmentCompareResource       = apiclient.EnvironmentCompareResource
	previewEnvironmentResource       = apiclient.PreviewEnvironmentResource
	previewEphemeralDatabaseResource = apiclient.PreviewEphemeralDatabaseResource
	previewDatabaseIsolationResource = apiclient.PreviewDatabaseIsolationResource
	setPreviewSettingsRequest        = apiclient.SetPreviewSettingsRequest
	previewSettingsResource          = apiclient.PreviewSettingsResource
	sweepPreviewEnvironmentsResult   = apiclient.SweepPreviewEnvironmentsResult

	userResource               = apiclient.UserResource
	createUserRequest          = apiclient.CreateUserRequest
	updateUserAbilitiesRequest = apiclient.UpdateUserAbilitiesRequest
	roleResource               = apiclient.RoleResource

	inviteResource       = apiclient.InviteResource
	createInviteResponse = apiclient.CreateInviteResponse

	policyResource           = apiclient.PolicyResource
	policyAttachmentResource = apiclient.PolicyAttachmentResource
	policyRequest            = apiclient.PolicyRequest
	attachPolicyRequest      = apiclient.AttachPolicyRequest

	deviceStartRequest  = apiclient.DeviceStartRequest
	deviceStartResponse = apiclient.DeviceStartResponse
	deviceTokenResponse = apiclient.DeviceTokenResponse

	secretKeyResource   = apiclient.SecretKeyResource
	gitSourceResource   = apiclient.GitSourceResource
	setGitSourceRequest = apiclient.SetGitSourceRequest

	integrationCatalogEntryResource = apiclient.IntegrationCatalogEntryResource
	appIntegrationResource          = apiclient.AppIntegrationResource

	sharedEnvVarResource = apiclient.SharedEnvVarResource

	webhookDeliveryResource     = apiclient.WebhookDeliveryResource
	replayWebhookDeliveryResult = apiclient.ReplayWebhookDeliveryResult

	deployCompareResource = apiclient.DeployCompareResource
	releaseNotesResource  = apiclient.ReleaseNotesResource
	deployCompareSide     = apiclient.DeployCompareSide
	deployCompareField    = apiclient.DeployCompareField

	promotePreviewResource = apiclient.PromotePreviewResource
	promotePreviewSide     = apiclient.PromotePreviewSide
	promoteAppRequest      = apiclient.PromoteAppRequest

	auditLogEntryResource = apiclient.AuditLogEntryResource
	listAuditLogOptions   = apiclient.ListAuditLogOptions
	purgeAuditLogResult   = apiclient.PurgeAuditLogResult

	rotateMasterKeyResult = apiclient.RotateMasterKeyResult
	secretBindingStatus   = apiclient.SecretBindingStatus
	secretRebindResult    = apiclient.SecretRebindResult

	systemPruneResult = apiclient.SystemPruneResult

	orphanReport                 = apiclient.OrphanReport
	orphanFinding                = apiclient.OrphanFinding
	orphanedVolumeResource       = apiclient.OrphanedVolumeResource
	cleanupOrphanedVolumesResult = apiclient.CleanupOrphanedVolumesResult

	oauthProviderSettingsResource      = apiclient.OAuthProviderSettingsResource
	updateOAuthProviderSettingsRequest = apiclient.UpdateOAuthProviderSettingsRequest
	emailSettingsResource              = apiclient.EmailSettingsResource
	ingressSettingsResource            = apiclient.IngressSettingsResource
	httpsStatusResource                = apiclient.HTTPSStatusResource
	imageAutoUpdateResource            = apiclient.ImageAutoUpdateResource
	buildHookResource                  = apiclient.BuildHookResource
	buildHookRequestResource           = apiclient.BuildHookRequestResource
	appSleepResource                   = apiclient.AppSleepResource
	canaryResource                     = apiclient.CanaryResource
	enableHTTPSRequest                 = apiclient.EnableHTTPSRequest
	dashboardURLResource               = apiclient.DashboardURLResource
	updateSettingsResource             = apiclient.UpdateSettingsResource
	deployURLCopiesResource            = apiclient.DeployURLCopiesResource
	accountSSHKey                      = apiclient.AccountSSHKey
	brandSettingsResource              = apiclient.BrandSettingsResource
	brandOverrides                     = apiclient.BrandOverrides
	aiAssistantSettingsResource        = apiclient.AIAssistantSettingsResource
	appStorageResource                 = apiclient.AppStorageResource
	certificateResource                = apiclient.CertificateResource
	renewCertificateResource           = apiclient.RenewCertificateResource
	gitProviderResource                = apiclient.GitProviderResource
	gitHubAppStatusResource            = apiclient.GitHubAppStatusResource
	gitHubAppRepoResource              = apiclient.GitHubAppRepoResource
	gitHubAppRepoListResource          = apiclient.GitHubAppRepoListResource
	gitHubAppRepoListErrResource       = apiclient.GitHubAppRepoListErrResource
	gitHubAppInstallationResource      = apiclient.GitHubAppInstallationResource
	gitHubAppInstallationListResource  = apiclient.GitHubAppInstallationListResource
	gitAppBranchResource               = apiclient.GitAppBranchResource
	useRepoAsSourceRequest             = apiclient.UseRepoAsSourceRequest
	useGitHubRepoAsSourceResponse      = apiclient.UseGitHubRepoAsSourceResponse
	serviceTemplateListItem            = apiclient.ServiceTemplateListItem
	serviceTemplateDetail              = apiclient.ServiceTemplateDetail
	customTemplateListItem             = apiclient.CustomTemplateListItem
	staticSiteResource                 = apiclient.StaticSiteResource
	staticSiteDetail                   = apiclient.StaticSiteDetail
	staticSiteDomain                   = apiclient.StaticSiteDomain

	tagResource         = apiclient.TagResource
	createTagRequest    = apiclient.CreateTagRequest
	attachAppTagRequest = apiclient.AttachAppTagRequest
	tagAppResource      = apiclient.TagAppResource

	nodeResourceUsageResource  = apiclient.NodeResourceUsageResource
	fleetResourceUsageRollup   = apiclient.FleetResourceUsageRollup
	fleetResourceUsageResource = apiclient.FleetResourceUsageResource

	capacityForecastMetric       = apiclient.CapacityForecastMetric
	nodeCapacityForecastResource = apiclient.NodeCapacityForecastResource
)

// printEnvContractWarning goes to stderr so a script reading stdout is unaffected.
func printEnvContractWarning(keys string) {
	// rev: 3a1912a17c9a
	_, _ = fmt.Fprintf(os.Stderr, "warning: env contract not met (%s); run 'apps env contract check' for details\n", keys)
}

// NewClient identifies requests as this CLI so the audit log can tell CLI actions apart.
func NewClient(baseURL, token string, extra ...apiclient.Option) *Client {
	otherServerAt = ""
	if strings.TrimRight(baseURL, "/") == defaultAPIURL {
		defaultURLProbe.Do(func() { defaultURLIsOther = hintIfNotLevelrail(baseURL, http.DefaultTransport, os.Stderr) })
		if defaultURLIsOther {
			otherServerAt = baseURL
		}
	}
	base := []apiclient.Option{apiclient.WithUserAgent(cliUserAgent()), apiclient.WithRetry(applyRetriesOverride(retryPolicyFromEnv(os.LookupEnv))), apiclient.WithTimeout(requestTimeout), apiclient.WithEnvContractWarning(printEnvContractWarning), apiclient.WithServerVersion(learnServerVersion), apiclient.WithReplayKeys(replayRouteKey, printReplayNotice)}
	if dryRunRequested {
		base = append(base, apiclient.WithDryRun())
	}
	return apiclient.NewClient(baseURL, token, append(base, extra...)...)
}

// Aliases apiclient's helpers; this and CoolifyClient share one URL and error-body helper.
func pathEscape(s string) string {
	return apiclient.PathEscape(s)
}

func extractErrorMessage(data []byte) string {
	return apiclient.ExtractErrorMessage(data)
}

// cliUserAgent names this CLI to the control plane and to any ingress firewall in front of it.
func cliUserAgent() string { return apiclient.CLIUserAgent(version.Version) }

var (
	defaultURLProbe   sync.Once
	defaultURLIsOther bool // what defaultURLProbe found
)

// otherServerAt is the latest client's address when that is the default URL and another service answers there.
var otherServerAt string

// hintIfNotLevelrail warns once when the zero-config default URL answers but is
// some other service, so a held port 8080 is not mistaken for a broken login. It reports whether it warned.
func hintIfNotLevelrail(baseURL string, rt http.RoundTripper, stderr io.Writer) bool {
	hc := &http.Client{Transport: apiclient.UserAgentTransport(rt, cliUserAgent()), Timeout: 700 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/healthz", nil) //nolint:gosec // G704: baseURL is the operator-configured API URL the CLI exists to call
	if err != nil {
		return false
	}
	resp, err := hc.Do(req) //nolint:gosec // G704: request targets the operator-configured API URL
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	var body struct {
		Status string `json:"status"`
	}
	if resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body) == nil && body.Status == "ok" {
		return false
	}
	if resp.StatusCode == http.StatusForbidden {
		// Desktop mode refuses this way, and the error itself says what to do.
		return false
	}
	_, _ = fmt.Fprintf(stderr, "hint: %s answers but is not a Levelrail API; set %s to your control plane URL\n", apiclient.ShownURL(baseURL), envLevelrailAPIURL)
	return true
}
