// DEV only scenario fixtures: small typed factories over the real wire types.
import type { AppListEntry, AppStatusSummary } from '../../types/appDetail'
import type { DatabaseListEntry } from '../../types/databaseDetail'
import type { NodeResource } from '../../types/nodeDetail'
import type { NodeResourceUsage } from '../../types/fleetResourceUsage'
import type { Deployment, DeploymentStatus } from '../../types/deployment'
import type { ProjectResource } from '../../types/projectDetail'
import type { Cluster } from '../../types/clusters'
import type { CloudAccount } from '../../types/cloudAccounts'
import type { NodeProviderResource } from '../../types/nodeProvision'
import type { Builder } from '../../queries/builders'
import type { Domain } from '../../queries/domains'
import type { TeamResource } from '../../queries/teams'
import type { UserResource } from '../../queries/users'
import type { AlertRule } from '../../types/alerts'

const MIN = 60_000
const HOUR = 60 * MIN
const DAY = 24 * HOUR

// Relative to now so "5 minutes ago" stays true whenever the page loads.
export function ago(ms: number): string {
  return new Date(Date.now() - ms).toISOString()
}
export function ahead(ms: number): string {
  return new Date(Date.now() + ms).toISOString()
}
export const minutes = (n: number) => n * MIN
export const hours = (n: number) => n * HOUR
export const days = (n: number) => n * DAY

export type NodeHealth =
  'healthy' | 'warn' | 'critical' | 'offline' | 'draining'

export interface NodeFixture {
  node: NodeResource
  usage: NodeResourceUsage
}

const GB = 1024 ** 3

export function makeNode(
  id: string,
  over: Partial<NodeResource> = {},
  health: NodeHealth = 'healthy',
  diskPercent = 40,
): NodeFixture {
  const offline = health === 'offline'
  const node: NodeResource = {
    id,
    name: id,
    address: `10.0.${id.length}.${(id.charCodeAt(0) % 200) + 10}`,
    status: offline ? 'offline' : 'online',
    schedulable: health !== 'draining',
    accepts_app_workloads: true,
    accepts_build_workloads: true,
    is_local: false,
    created_at: ago(days(40)),
    joined_at: ago(days(40)),
    last_seen_at: offline ? ago(hours(5)) : ago(8_000),
    offline_since: offline ? ago(hours(5)) : undefined,
    resource_count: 4,
    ...over,
  }
  const diskTotal = 200 * GB
  const pct = health === 'critical' ? 96 : health === 'warn' ? 83 : diskPercent
  const usage: NodeResourceUsage = {
    node_id: id,
    name: node.name,
    is_local: node.is_local,
    cpu_percent: health === 'critical' ? 91 : 22,
    memory_usage_bytes: 5 * GB,
    memory_total_bytes: 16 * GB,
    memory_available_bytes: 8 * GB,
    disk_used_bytes: Math.round((diskTotal * pct) / 100),
    disk_total_bytes: diskTotal,
  }
  return {
    node,
    usage: offline ? { ...usage, disk_used_bytes: undefined } : usage,
  }
}

const SUMMARY = {
  running: { label: 'Running', variant: 'success' },
  stopped: { label: 'Stopped', variant: 'muted' },
  failed: {
    label: 'Failed',
    variant: 'destructive',
    reason: 'CrashLoopBackOff',
    message: 'Container exited with code 1',
  },
  deploying: { label: 'Deploying', variant: 'muted' },
} satisfies Record<string, AppStatusSummary>
export type AppState = keyof typeof SUMMARY

export function makeApp(
  name: string,
  over: Partial<AppListEntry> = {},
  state: AppState = 'running',
): AppListEntry {
  return {
    name,
    image: `ghcr.io/acme/${name.slice(0, 20)}:latest`,
    port: 3000,
    bind_address: 'private',
    strategy: 'rolling',
    replicas: 1,
    suspended: state === 'stopped',
    env_dirty: false,
    domains: [`${name.slice(0, 24)}.example.com`],
    status: SUMMARY[state],
    summary: {
      ready: state === 'running' ? 'true' : 'false',
      last_deploy_at: ago(hours(3)),
    },
    ...over,
  }
}

export function makeDatabase(
  name: string,
  engine: string,
  version: string,
  over: Partial<DatabaseListEntry> = {},
): DatabaseListEntry {
  return {
    name,
    engine,
    version,
    status: SUMMARY.running,
    ...over,
  }
}

export function makeDomain(
  domain: string,
  service: string,
  over: Partial<Domain> = {},
): Domain {
  return {
    domain,
    service_name: service,
    waf_enabled: false,
    has_redirect: false,
    maintenance_enabled: false,
    has_basic_auth: false,
    tls_days_left: 60,
    ...over,
  }
}

export function makeDeploy(
  id: string,
  app: string,
  status: DeploymentStatus,
  startedAgoMs: number,
  over: Partial<Deployment> = {},
): Deployment {
  const done = status !== 'building' && status !== 'queued'
  return {
    id,
    app,
    status,
    trigger: 'git push',
    environment: 'production',
    image: `ghcr.io/acme/${app.slice(0, 20)}`,
    image_ref: `ghcr.io/acme/${app.slice(0, 20)}:${id.slice(-7)}`,
    image_digest: '',
    digest_reason: '',
    rollout_state: '',
    commit_sha: id.padEnd(40, 'a').slice(0, 40),
    branch: 'main',
    commit_message: 'Update dependencies and tune health checks',
    author: 'dana',
    pr_number: null,
    started_at: ago(startedAgoMs),
    finished_at: done ? ago(startedAgoMs - 70_000) : null,
    duration_ms: done ? 70_000 : null,
    steps: null,
    error_summary: status === 'failed' ? 'build step exited with code 2' : null,
    reason_code: '',
    reason: '',
    rollback_of: null,
    rolled_back_by: null,
    superseded_by: null,
    is_live: status === 'ready',
    approval_id: null,
    queued_at: null,
    queue_position: null,
    wait_reason: null,
    blocked_by: null,
    canceled_by: null,
    preview_image_url: null,
    sbom_packages: null,
    vuln_counts: null,
    ...over,
  }
}

export function makeProject(
  id: string,
  name: string,
  over: Partial<ProjectResource> = {},
): ProjectResource {
  return { id, name, created_at: ago(days(60)), ...over }
}

export function makeBuilder(id: string, over: Partial<Builder> = {}): Builder {
  return {
    id,
    name: id,
    status: 'ready',
    paused: false,
    tier: 'managed',
    os: 'linux',
    arch: 'amd64',
    agent_version: '2.0.0',
    cpu_cores: 8,
    pressure: 'ok',
    slots_used: 0,
    slots_total: 4,
    active_builds: 0,
    waiting: 0,
    accepts_app_workloads: false,
    labels: null,
    last_seen_at: ago(5_000),
    last_build_at: ago(hours(2)),
    recent_builds: 14,
    recent_failed: 1,
    avg_build_ms: 92_000,
    ...over,
  }
}

export function makeCluster(
  name: string,
  over: Partial<Cluster> = {},
): Cluster {
  return {
    name,
    server: `https://${name}.k8s.example.com:6443`,
    auth_mode: 'token',
    kind: 'remote',
    created_at: ago(days(20)),
    last_checked_at: ago(minutes(2)),
    last_check_class: 'ok',
    ...over,
  }
}

export function makeProvider(
  provider: string,
  connected: boolean,
  over: Partial<NodeProviderResource> = {},
): NodeProviderResource {
  return {
    provider,
    has_token: connected,
    connected,
    status: connected ? 'connected' : 'not_connected',
    label: connected ? `${provider} prod` : undefined,
    connected_at: connected ? ago(days(12)) : undefined,
    ...over,
  }
}

export function makeCloudAccount(
  id: string,
  provider: string,
  over: Partial<CloudAccount> = {},
): CloudAccount {
  return {
    id,
    provider,
    label: `${provider} account`,
    method: 'api_key',
    config: {},
    status: 'active',
    linked: true,
    created_at: ago(days(30)),
    updated_at: ago(days(1)),
    ...over,
  }
}

export function makeTeam(
  id: string,
  name: string,
  over: Partial<TeamResource> = {},
): TeamResource {
  return {
    id,
    name,
    default: false,
    role: 'admin',
    member_count: 4,
    created_at: ago(days(90)),
    ...over,
  }
}

export function makeUser(
  id: string,
  display: string,
  over: Partial<UserResource> = {},
): UserResource {
  return {
    id,
    email: `${display.toLowerCase().replace(/\s+/g, '.')}@example.com`,
    display_name: display,
    has_password: true,
    providers: [],
    abilities: ['read', 'write', 'deploy'],
    is_first_user: false,
    created_at: ago(days(80)),
    last_login_at: ago(hours(6)),
    disabled: false,
    must_change_password: false,
    ...over,
  }
}

export function makeAlert(
  id: string,
  app: string,
  over: Partial<AlertRule> = {},
): AlertRule {
  return {
    id,
    name: `High memory on ${app}`.slice(0, 80),
    kind: 'threshold',
    resource_id: app,
    metric: 'memory_percent',
    comparator: '>',
    threshold: 90,
    for_duration: '5m',
    restart_count_threshold: 0,
    enabled: true,
    ...over,
  }
}

// Wraps an index into the list so fixture loops never read past the end.
export function pick<T>(items: readonly T[], i: number): T {
  const item = items[i % items.length]
  if (item === undefined) throw new Error('pick: empty list')
  return item
}
