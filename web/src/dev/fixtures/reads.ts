// DEV only: typed bodies for the shell and page reads that need no per scenario data.
import { databaseViewerRead } from './databaseViewerReads'
import { statusPageRead } from './statusPageReads'
import { buildRead } from './buildReads'
import type { AccountAppearanceBody } from './readTypes'
import type { AppsSummary } from '../../queries/appPages'
import type { BackupCoverage } from '../../types/backupCoverage'
import type { BackupHealth } from '../../types/backupProtection'
import type { AppMetricsSummary } from '../../types/appsMetrics'
import type { ChangelogResponse } from '../../queries/changelog'
import type { DockerHealth } from '../../queries/dockerIntegration'
import type { DoctorReport } from '../../queries/systemDoctor'
import type { FunctionsList } from '../../queries/functions'
import type { InboxPrefs, InboxState } from '../../queries/inbox'
import type { LocalModeInfo } from '../../queries/localMode'
import type { MeOnboarding } from '../../queries/meOnboarding'
import type { Preferences } from '../../queries/accountSelf'
import type { RuntimeSettingsResponse } from '../../types/runtimeSettings'
import type { SetupGuide } from '../../lib/setupGuide'
import type { SignInRequests } from '../../queries/signIn'
import type { SystemStatus } from '../../queries/systemStatus'
import type { TrafficSummary } from '../../queries/trafficSummary'
import type { TwoFactorStatus } from '../../types/twoFactor'
import type { UpdateStatus } from '../../queries/updates'
import type { VacationFreeze } from '../../queries/vacationFreeze'
import type { MyCredentials } from '../../queries/myCredentials'
import type { AccessSetup } from '../../queries/accessSetup'
import type { AppLinksResource } from '../../components/apps/links/useAppLinks'
import type { AppMaintenance } from '../../queries/appMaintenance'
import type { AppUrls } from '../../queries/appUrls'
import type { BackupReadiness } from '../../types/backupReadiness'
import type { BuildQueue } from '../../queries/buildQueue'
import type { BuildRunnersView } from '../../queries/buildRunners'
import type { CloudflareDnsSettings } from '../../queries/cloudflareDns'
import type { CloudflareHub } from '../../queries/cloudflareHub'
import type { ControlPlaneDr } from '../../queries/controlPlaneDr'
import type { AdvisorFindings } from '../../types/resourceAdvisor'
import type { DeliveryMetrics } from '../../queries/deliveryMetrics'
import type { DomainSearchVisibility } from '../../queries/domainSearchVisibility'
import type { FleetMaintenance } from '../../queries/domainMaintenance'
import type { GoogleCloudDnsSettings } from '../../queries/googleCloudDns'
import type { PublishLock } from '../../queries/publishLock'
import type { ReachabilityReport } from '../../queries/doctorReachability'
import type { ResilienceReport as OutageResilienceReport } from '../../queries/outageResilience'
import type { ResilienceReport } from '../../queries/resilience'
import type { RestoreProof } from '../../queries/restoreProof'
import type { Route53DnsSettings } from '../../queries/route53Dns'
import type { ServerAddress } from '../../queries/serverAddress'
import type { AppNetwork } from '../../queries/appNetwork'
import type { AppRestartSchedule } from '../../queries/appRestartSchedule'
import type { ConsoleList } from '../../queries/resources'
import type { HttpsStatus } from '../../queries/httpsStatus'
import type { SleepFleet } from '../../queries/sleepFleet'
import type { UsageSummary } from '../../queries/usageSummary'
import type {
  BackupsSummary,
  CloudSummary,
  SecuritySummary,
  SloSummary,
} from '../../queries/fleetSummaries'
import type { ScenarioData } from './scenarios'
import { NO_FIXTURE } from './noFixture'
import { databaseRead } from './databaseReads'
import { dialogRead } from './dialogReads'
import type { ClonePreview } from '../../queries/apps'
import type { AppGroup } from '../../types/appGroup'
import type { AppProcesses } from '../../queries/appProcesses'
import type { RuntimeOptionsResource } from '../../queries/runtimeOptions'
import { recoveryFixture } from './recoveryFixtures'
import type { ZonesView } from '../../types/placementDecision'
import type { NodeDomains } from '../../types/nodeOnboarding'
import {
  MARKETPLACE,
  PLUGIN_KEYS,
  SCALEWAY_REGIONS,
  SCALEWAY_SIZES,
  betaFeatureRows,
} from './pluginFixtures'
import { takeChosenLanguage } from '../../lib/languages'
import type { ProviderCapabilities } from '../../lib/providerCapabilities'
import type { UptimeReportRow } from '../../queries/statusUptime'
import type { AutoStatus, UpgradePolicy } from '../../queries/upgradeSchedule'
import type { Connection, CatalogEntry } from '../../types/connections'
import type { NetworkShare } from '../../types/networkShare'
import type { HealthPresetCatalog } from '../../queries/healthPresets'
import type { VolumeUsage } from '../../queries/volumeUsage'
import type { BuildCacheSetting } from '../../types/storage'
import type { GitProviderStatus } from '../../types/gitProviders'

import {
  DASHBOARD_TEMPLATES,
  dashboardList,
  scheduleOverview,
} from './overviewFixtures'

export { NO_FIXTURE }

const NOW = new Date().toISOString()

export const SELF_VERSION = '2.0.0'

const RUNTIME: RuntimeSettingsResponse = {
  settings: [],
  restart: { supported: true, pending_restart: false },
}

const SYSTEM_STATUS: SystemStatus = {
  secrets_configured: true,
  telemetry_configured: true,
  alerts_configured: true,
  docker_connected: true,
}

const DOCKER: DockerHealth = {
  reachable: true,
  version: '27.0.0',
  arch: 'amd64',
  os: 'linux',
  rootless: false,
  disk_total_bytes: 500_000_000_000,
  disk_reclaimable_bytes: 2_000_000_000,
  checked_at: NOW,
  checks: [],
  unresponsive: false,
}

const DOCTOR: DoctorReport = { ok: true, checks: [] }

const UPDATES: UpdateStatus = {
  current_version: SELF_VERSION,
  latest_version: SELF_VERSION,
  update_available: false,
  release_url: null,
  published_at: null,
}

const CHANGELOG: ChangelogResponse = {
  current_version: SELF_VERSION,
  entries: [],
}

const INBOX_STATE: InboxState = { read_ids: [], archived_ids: [] }

const INBOX_PREFS: InboxPrefs = {
  min_severity: 'info',
  muted_apps: [],
  digest_enabled: false,
  digest_hour: 8,
  digest_channel_id: '',
}

const SIGN_IN: SignInRequests = { codes: [], approvals: [] }

function preferences(): Preferences {
  return {
    timezone: 'UTC',
    language: takeChosenLanguage() || 'en',
    theme: '',
    landing_page: '',
    gravatar: false,
  }
}

const ZONES: ZonesView = { zones: [], nodes: [], labeled: false }
const NODE_DOMAINS: NodeDomains = {
  providers: [],
  regions: [],
  zones: [],
  unlabeled_nodes: 0,
  total_nodes: 0,
  risks: [],
}

const BACKUP_COVERAGE: BackupCoverage = {
  summary: {
    total: 0,
    protected: 0,
    verified: 0,
    unverified: 0,
    never_ran: 0,
    failing: 0,
    unprotected: 0,
    scratch: 0,
    storage_bytes: 0,
  },
  resources: [],
  targets: [],
  defaults: { schedule: '0 3 * * *', retain: 7, retain_days: 30 },
  encryption: { enabled: false, key_stored_off_box: false },
}

const BACKUP_HEALTH: BackupHealth = {
  resources: [],
  targets: [],
  encryption: { enabled: false, codec: '' },
}

const CREDENTIALS: MyCredentials = { sessions: [], tokens: [] }
const TWO_FACTOR: TwoFactorStatus = {
  enabled: false,
  recovery_codes_remaining: 0,
}
const VACATION: VacationFreeze = { active: false, days_left: 0 }
const TRAFFIC: TrafficSummary = {}
const FUNCTIONS: FunctionsList = { window_seconds: 3600, functions: [] }
const LOCAL: LocalModeInfo = { enabled: false, reset_supported: false }
const QUICKSTART = {
  steps: [
    {
      id: 'first_deploy',
      done: true,
      skipped: false,
      href: '/apps',
      optional: false,
    },
    {
      id: 'open_app',
      done: false,
      skipped: false,
      href: '/apps',
      optional: false,
    },
  ],
  done: 1,
  total: 2,
  next_step: 'open_app',
  dismissed: false,
}

const ONBOARDING: MeOnboarding = {
  state: 'completed',
  current_step: '',
  flow_version: 1,
  enabled: false,
}
const GUIDE: SetupGuide = {
  steps: [],
  ready_percent: 100,
  done: 0,
  total: 0,
  complete: true,
  hidden: true,
}
const APPEARANCE: AccountAppearanceBody = { value: null }

const BACKUP_READINESS: BackupReadiness = {
  verdict: 'unknown',
  thresholds: {
    max_backup_age_hours: 26,
    max_verify_age_hours: 170,
    max_copy_lag_hours: 6,
    max_running_hours: 12,
  },
  summary: {
    total: 0,
    ready: 0,
    at_risk: 0,
    not_ready: 0,
    unknown: 0,
    without_loss_window: 0,
  },
  resources: [],
}

const BUILD_QUEUE: BuildQueue = {
  state: 'running',
  drained: false,
  slots: { used: 0, total: 2 },
  running: [],
  queued: [],
  recent: [],
}

const BUILD_RUNNERS: BuildRunnersView = { strategy: 'auto', runners: [] }

const CLOUDFLARE: CloudflareHub = {
  connected: false,
  help: { token_url: '', recommended_permissions: [] },
}

const DELIVERY_UNKNOWN = { value: null, samples: 0 }
const DELIVERY: DeliveryMetrics = {
  truncated: false,
  covered_since: NOW,
  apps_in_scope: 0,
  deploy_frequency_per_day: DELIVERY_UNKNOWN,
  lead_time_seconds: DELIVERY_UNKNOWN,
  change_failure_rate: DELIVERY_UNKNOWN,
  time_to_restore_seconds: DELIVERY_UNKNOWN,
}

const REACHABILITY: ReachabilityReport = {
  status: 'ok',
  message: '',
  ports: [],
  dialback_enabled: false,
}

const FLEET_MAINTENANCE: FleetMaintenance = {
  items: [],
  max_duration_seconds: 86_400,
  attention_after_seconds: 3_600,
}

const RESILIENCE: ResilienceReport = {
  scenarios: [],
  latest: [],
  not_yet_measured: [],
}

const OUTAGE_RESILIENCE: OutageResilienceReport = {
  generated_at: NOW,
  simulated: false,
  overall: 'pass',
  scopes: [],
}

const SERVER_ADDRESS: ServerAddress = {
  source: 'none',
  detected: {},
  override: {},
  behind_nat: false,
  tls_terminated_upstream: false,
}

const ACCESS: AccessSetup = {
  mode: 'ip',
  mode_source: 'detected',
  domain: '',
  options: [],
  current: { dashboard_url: '', primary_domain: '', apps_base_domain: '' },
  suggestion: null,
}

const CLOUDFLARE_DNS: CloudflareDnsSettings = {
  enabled: false,
  has_token: false,
}
const GOOGLE_DNS: GoogleCloudDnsSettings = { enabled: false, has_key: false }
const ROUTE53_DNS: Route53DnsSettings = {
  enabled: false,
  has_access_key_id: false,
  has_secret_access_key: false,
}

const CONTROL_PLANE_DR: ControlPlaneDr = {
  enabled: false,
  configured: false,
  target_id: '',
  install_id: '',
  recipients: [],
  schedule: '',
  drill_schedule: '',
  retain_daily: 7,
  retain_weekly: 4,
  retain_monthly: 6,
  escrow_target_id: '',
  last_drill: { ok: false, partial: false, detail: '', duration_ms: 0 },
  drill_identity_configured: false,
  backup_running: false,
  drill_running: false,
  checklist: {
    destination_chosen: false,
    recipient_set: false,
    escrow_acknowledged: false,
    drill_passed: false,
  },
  warnings: [],
}

const BACKUPS_SUMMARY: BackupsSummary = {
  total: 0,
  protected: 0,
  unprotected: 0,
  failing: 0,
  never_ran: 0,
  unverified: 0,
  oldest_latest_age_seconds: 0,
}
const SECURITY_SUMMARY: SecuritySummary = {
  score: 100,
  grade: 'A',
  counts: {
    critical: 0,
    high: 0,
    medium: 0,
    low: 0,
    unknown: 0,
    passing: 0,
    recommended: 0,
  },
  policy: {
    approval_scope: 'none',
    new_device_approval: false,
    max_token_lifetime_days: 90,
    disable_unused_days: 0,
  },
}
const SLO_SUMMARY: SloSummary = {
  rules: 0,
  apps: 0,
  firing: 0,
  paging: 0,
  healthy: 0,
  worst: [],
}
const CLOUD_SUMMARY: CloudSummary = { total: 0, providers: [], accounts: [] }
const EMPTY_CONNECTIONS: Connection[] = []
const EMPTY_CATALOG: CatalogEntry[] = []
const EMPTY_SHARES: NetworkShare[] = []
const HEALTH_PRESETS: HealthPresetCatalog = {
  presets: [],
  readiness: { interval_seconds: 10, timeout_seconds: 2, failures: 3 },
  liveness: { interval_seconds: 10, timeout_seconds: 2, failures: 3 },
}
const EMPTY_CAPABILITIES: ProviderCapabilities = {
  provider: '',
  account_id: '',
  method: '',
  checked_at: NOW,
  cached: true,
  capabilities: [],
}
const EMPTY_UPTIME: { month: string; rows: UptimeReportRow[] } = {
  month: NOW.slice(0, 7),
  rows: [],
}
// One path serves both the status and the schedule policy.
const AUTO_STATUS: AutoStatus & UpgradePolicy = {
  state: 'off',
  can_apply: false,
  check_failures: 0,
  mode: 'patch',
  effective: 'paused',
  window_cron: '0 3 * * *',
  window_duration_minutes: 60,
  timezone: 'UTC',
  server_timezone: 'UTC',
  min_release_age_days: 1,
  notify_channel_ids: [],
  paused: true,
  next_window: null,
}
const EMPTY_CACHE: BuildCacheSetting[] = []
const EMPTY_GIT_PROVIDERS: GitProviderStatus[] = []
const EMPTY_VOLUME_USAGE: VolumeUsage[] = []

const RESOURCES: ConsoleList = { items: [], total: 0, counts: {} }
const SLEEP: SleepFleet = {
  enabled: 0,
  sleeping: 0,
  reclaimed_bytes: 0,
  apps: [],
}
const HTTPS: HttpsStatus = { state: 'off', staging: false }
const USAGE_SUMMARY: UsageSummary = {
  local_cpu_cores: 2,
  databases: [],
  volumes: { scope: 'local', total_bytes: 0, unknown_count: 0, items: [] },
  backups: { total_bytes: 0, count: 0, items: [] },
}

function restartSchedule(app: string): AppRestartSchedule {
  return { app, min_interval: '1h' }
}

function appNetwork(): AppNetwork {
  return { container_port: 8080, running: true }
}

function appUrls(app: string): AppUrls {
  return {
    app,
    container_port: 8080,
    bind_address: '0.0.0.0',
    running: true,
    local_node: true,
    addresses: [],
  }
}

function restoreProof(app: string): RestoreProof {
  return {
    app,
    state: 'none',
    proven: 0,
    total: 0,
    interval_hours: 168,
    resources: [],
  }
}

function appMaintenance(app: string): AppMaintenance {
  return {
    app,
    enabled: false,
    all: false,
    total_domains: 0,
    active_domains: 0,
    domains: [],
  }
}

const PUBLISH_LOCK: PublishLock = { locked: false, held_builds: [] }

// Reads whose consumer treats a missing feature as a normal state, so a typed 404 is the faithful answer.
const ABSENT = [
  /^\/api\/v1\/system\/proxy-integration$/,
  /^\/api\/v1\/apps\/[^/]+\/(edge|git-source|pending-changes|template-upgrade|resource-recommendation|sleep|status|metrics|requests|labels|health-score|health-explain|failure-context)$/,
  /^\/api\/v1\/usage\/report$/,
  /^\/api\/v1\/databases\/[^/]+\/(explorer\/capabilities|provision|placement\/decision)$/,
  /^\/api\/v1\/diagnose\//,
  /^\/api\/v1\/apps\/[^/]+\/(analysis\/reports|cache|cloudflare|jobs|notes|preview|preview\/history|previews|releases|visitors|vitals)$/,
  /^\/api\/v1\/apps\/[^/]+\/domains\/[^/]+\/check$/,
  /^\/api\/v1\/nodes\/[^/]+\/metrics$/,
]

export function isAbsentRead(path: string): boolean {
  return ABSENT.some((re) => re.test(path))
}

// Only the first app owns a volume, matching the storage inventory fixture.
function clonePreview(data: ScenarioData, name: string): ClonePreview {
  const app = data.apps.find((a) => a.name === name)
  return {
    source: name,
    will_copy: ['image, port and command', 'plain environment variables'],
    will_not_copy: ['domains', 'volume data (unless you choose to copy it)'],
    secret_names: [],
    data_volumes: app && app === data.apps[0] ? ['uploads'] : [],
    source_domains: app?.domains ?? [],
  }
}

// A scenario app is a single service group, so app_id (compose only) stays unset.
function appGroup(data: ScenarioData, name: string): AppGroup | null {
  const app = data.apps.find((a) => a.name === name)
  return app ? { services: [app], status: app.status } : null
}

function runtimeOptions(app: string, service: string): RuntimeOptionsResource {
  return {
    app,
    service,
    revision: 'demo',
    runtime: {},
    editable: ['init', 'stop_timeout', 'pids_limit', 'tmpfs', 'dns'],
    bounds: {
      tmpfs_max: 8,
      tmpfs_bytes_max: 1 << 30,
      extra_hosts_max: 16,
      dns_max: 3,
      stop_timeout_max_seconds: 600,
      pids_limit_max: 4096,
      ulimit_count_max: 1 << 20,
      ulimit_bytes_max: 1 << 30,
      ulimits: ['nofile', 'nproc'],
      sysctls: ['net.core.somaxconn'],
    },
  }
}

// Reads keyed by app, domain, database or project name.
function scopedRead(data: ScenarioData, path: string): unknown {
  const m = /^\/api\/v1\/(apps|databases|projects)\/([^/]+)\/(.+)$/.exec(path)
  if (!m) return dialogRead(path) ?? NO_FIXTURE
  const name = decodeURIComponent(m[2] ?? '')
  const tail = m[3] ?? ''
  if (m[1] === 'databases')
    return databaseViewerRead(tail) ?? databaseRead(data, name, tail)
  if (m[1] === 'projects')
    return tail === 'environments' || tail === 'env' ? [] : NO_FIXTURE
  const domain = /^domains\/([^/]+)\/search-visibility$/.exec(tail)
  if (domain) {
    const body: DomainSearchVisibility = {
      domain: decodeURIComponent(domain[1] ?? ''),
      hidden: false,
    }
    return body
  }
  const service = /^services\/([^/]+)\/runtime$/.exec(tail)
  if (service) return runtimeOptions(name, decodeURIComponent(service[1] ?? ''))
  switch (tail) {
    case 'deploy-attempts':
    case 'secret-leaks':
    case 'alert-history':
      return []
    case 'containers':
    case 'connections':
      return []
    case 'timeline':
      return { items: [] }
    case 'group':
      return appGroup(data, name) ?? NO_FIXTURE
    case 'processes':
      return { processes: [] } satisfies AppProcesses
    case 'clone/preview':
      return clonePreview(data, name)
    case 'restart-schedule':
      return restartSchedule(name)
    case 'network':
      return appNetwork()
    case 'links': {
      const body: AppLinksResource = { app: name, links: [], max: 5 }
      return body
    }
    case 'maintenance':
      return appMaintenance(name)
    case 'publish-lock':
      return PUBLISH_LOCK
    case 'restore-proof':
      return restoreProof(name)
    case 'rollback-targets':
      return { targets: [] }
    case 'urls':
      return appUrls(name)
    default:
      return NO_FIXTURE
  }
}

function appsSummary(data: ScenarioData): AppsSummary {
  const count = (label: string) =>
    data.apps.filter((a) => a.status.label === label).length
  const running = count('Running')
  const failing = data.apps.filter(
    (a) => a.status.variant === 'destructive',
  ).length
  return {
    total: data.apps.length,
    running,
    failing,
    deploying: count('Deploying'),
    stopped: count('Stopped'),
    attention: failing,
    by_environment: {},
  }
}

function appsMetrics(data: ScenarioData): AppMetricsSummary[] {
  return data.apps.map((a) => ({
    name: a.name,
    has_traffic: false,
    rate_per_sec: 0,
    error_rate_5xx: 0,
    p95_ms: 0,
    spark: [],
  }))
}

// Exact path reads; a body built from scenario data takes the function form.
export function staticRead(data: ScenarioData, path: string): unknown {
  // The empty scenario keeps the unconfigured status page.
  const status = data.apps.length > 0 ? statusPageRead(path) : undefined
  if (status !== undefined) return status
  const builds = buildRead(data, path)
  if (builds !== undefined) return builds
  switch (path) {
    case '/api/v1/settings/runtime':
      return RUNTIME
    case '/api/v1/updates/self-upgrade/attempts':
      return { attempts: [] }
    case '/api/v1/updates':
      return UPDATES
    case '/api/v1/system/status':
      return SYSTEM_STATUS
    case '/api/v1/system/doctor':
      return DOCTOR
    case '/api/v1/docker/health':
      return DOCKER
    case '/api/v1/changelog':
      return CHANGELOG
    case '/api/v1/previews':
      return {
        limits: { max_per_app: 5, max_total: 20, live_total: 0 },
        previews: [],
      }
    case '/api/v1/silences':
      return { silences: [] }
    case '/api/v1/inbox':
    case '/api/v1/deploys/failed':
    case '/api/v1/deploy-approvals':
    case '/api/v1/auth/passkeys':
      return path === '/api/v1/deploy-approvals' ? { approvals: [] } : []
    case '/api/v1/inbox/state':
      return INBOX_STATE
    case '/api/v1/inbox/preferences':
      return INBOX_PREFS
    case '/api/v1/inbox/unread-count':
      return { unread: 0 }
    case '/api/v1/attention/feed':
    case '/api/v1/auth/device/activity':
      return { items: [] }
    case '/api/v1/auth/device/requests':
      return []
    case '/api/v1/auth/sign-in-requests':
      return SIGN_IN
    case '/api/v1/auth/preferences':
      return preferences()
    case '/api/v1/nodes/zones':
      return ZONES
    case '/api/v1/nodes/domains':
      return NODE_DOMAINS
    case '/api/v1/auth/my-credentials':
      return CREDENTIALS
    case '/api/v1/auth/2fa':
      return TWO_FACTOR
    case '/api/v1/auth/recovery-status':
      return recoveryFixture(data, window.location.search) ?? NO_FIXTURE
    case '/api/v1/announcements/banner':
      return { items: [] }
    case '/api/v1/dev-mode':
      return { enabled: false, experimental: data.experimental }
    case '/api/v1/settings/beta-features':
      return betaFeatureRows(data.experimental)
    case '/api/v1/plugins':
      return data.plugins
    case '/api/v1/plugin-keys':
      return PLUGIN_KEYS
    case '/api/v1/plugin-marketplace':
      return MARKETPLACE
    case '/api/v1/settings/dns-provider-plugin':
      return { plugin: '', provider: '' }
    case '/api/v1/node-providers/scaleway/regions':
      return SCALEWAY_REGIONS
    case '/api/v1/node-providers/scaleway/sizes':
      return SCALEWAY_SIZES
    case '/api/v1/node-providers/scaleway/capabilities':
      return EMPTY_CAPABILITIES
    case '/api/v1/local-mode':
      return LOCAL
    case '/api/v1/me/follows':
      return { apps: [] }
    case '/api/v1/me/onboarding':
      return ONBOARDING
    case '/api/v1/me/quickstart':
      return QUICKSTART
    case '/api/v1/me/preferences/appearance':
      return APPEARANCE
    case '/api/v1/me/preferences/layout':
      return { layout: null }
    case '/api/v1/me/preferences/ui-mode':
      return { mode: null }
    case '/api/v1/me/preferences/view-mode':
      return {}
    case '/api/v1/settings/vacation-freeze':
      return VACATION
    case '/api/v1/scheduled-maintenance':
      return []
    case '/api/v1/schedules':
      return scheduleOverview(data)
    case '/api/v1/dashboards':
      return dashboardList(data)
    case '/api/v1/dashboards/templates':
      return DASHBOARD_TEMPLATES
    case '/api/v1/traffic/summary':
      return TRAFFIC
    case '/api/v1/setup/guide':
      return GUIDE
    case '/api/v1/functions':
      return FUNCTIONS
    case '/api/v1/apps-summary':
      return appsSummary(data)
    case '/api/v1/apps-metrics':
      return appsMetrics(data)
    case '/api/v1/backups/drills':
      return []
    case '/api/v1/resource-advisor/findings':
      return { generated_at: NOW, findings: [] } satisfies AdvisorFindings
    case '/api/v1/backups/health':
      return BACKUP_HEALTH
    case '/api/v1/node-provisions':
    case '/api/v1/sleep/schedules':
      return []
    case '/api/v1/backups/readiness':
      return BACKUP_READINESS
    case '/api/v1/builds/queue':
      return BUILD_QUEUE
    case '/api/v1/builds/runners':
      return BUILD_RUNNERS
    case '/api/v1/cloudflare':
      return CLOUDFLARE
    case '/api/v1/delivery-metrics':
      return DELIVERY
    case '/api/v1/doctor/reachability':
      return REACHABILITY
    case '/api/v1/network/port-mapping':
      return {
        enabled: false,
        internal_ip: '192.168.1.10',
        gateway: '192.168.1.1',
        wanted: [80, 443],
      }
    case '/api/v1/maintenance/domains':
      return FLEET_MAINTENANCE
    case '/api/v1/resilience':
      return RESILIENCE
    case '/api/v1/system/resilience':
      return OUTAGE_RESILIENCE
    case '/api/v1/system/server-address':
      return SERVER_ADDRESS
    case '/api/v1/setup/access':
      return ACCESS
    case '/api/v1/settings/cloudflare-dns':
      return CLOUDFLARE_DNS
    case '/api/v1/settings/google-cloud-dns':
      return GOOGLE_DNS
    case '/api/v1/settings/route53-dns':
      return ROUTE53_DNS
    case '/api/v1/system/control-plane-dr':
      return CONTROL_PLANE_DR
    case '/api/v1/node-pools':
      return { pools: [] }
    case '/api/v1/saved-views':
      return { views: [] }
    case '/api/v1/alert-coverage':
      return { failures: [], rows: [], silent: 0, off: 0 }
    case '/api/v1/alert-defaults':
    case '/api/v1/database-engines':
    case '/api/v1/nodes/join-tokens':
    case '/api/v1/organizations':
    case '/api/v1/plugin-panels':
    case '/api/v1/environments':
    case '/api/v1/recently-deleted':
    case '/api/v1/static-sites':
    case '/api/v1/tags':
    case '/api/v1/alert-history':
    case '/api/v1/audit-log':
    case '/api/v1/backup-targets':
    case '/api/v1/service-templates':
    case '/api/v1/gpus':
    case '/api/v1/imports/platform/databases':
      return []
    case '/api/v1/apps-deploy-attempts':
      return { apps: {} }
    case '/api/v1/sleep':
      return SLEEP
    case '/api/v1/settings/ingress/https':
      return HTTPS
    case '/api/v1/backups/summary':
      return BACKUPS_SUMMARY
    case '/api/v1/security/summary':
      return SECURITY_SUMMARY
    case '/api/v1/slo/summary':
      return SLO_SUMMARY
    case '/api/v1/cloud/summary':
      return CLOUD_SUMMARY
    case '/api/v1/usage/summary':
      return USAGE_SUMMARY
    case '/api/v1/build-cache':
      return EMPTY_CACHE
    case '/api/v1/connections':
      return { connections: EMPTY_CONNECTIONS }
    case '/api/v1/connections/catalog':
      return { catalog: EMPTY_CATALOG }
    case '/api/v1/git-providers':
      return EMPTY_GIT_PROVIDERS
    case '/api/v1/health-presets':
      return HEALTH_PRESETS
    case '/api/v1/logs/queries':
      return []
    case '/api/v1/network-shares':
      return EMPTY_SHARES
    case '/api/v1/node-providers/aws/capabilities':
    case '/api/v1/node-providers/digitalocean/capabilities':
    case '/api/v1/node-providers/hetzner/capabilities':
      return { ...EMPTY_CAPABILITIES, provider: path.split('/')[4] ?? '' }
    case '/api/v1/status-page/uptime-report':
      return EMPTY_UPTIME
    case '/api/v1/storage/volume-usage':
      return EMPTY_VOLUME_USAGE
    case '/api/v1/updates/auto':
      return AUTO_STATUS
    case '/api/v1/backups/coverage':
      return BACKUP_COVERAGE
    case '/api/v1/go-live/status':
      return { domains: [] }
    case '/api/v1/shell/live':
      return { version: SELF_VERSION, entries: [] }
    case '/api/v1/resources':
      return RESOURCES
    default:
      return scopedRead(data, path)
  }
}
