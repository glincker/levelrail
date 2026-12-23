// DEV only: control plane reads (restart, profile, janitor, disk, storage, observability).
import type { SystemRestartInfo } from '../../queries/systemRestart'
import type { ServerProfile } from '../../queries/serverProfile'
import type {
  JanitorStatus,
  JanitorReport,
  JanitorPolicy,
} from '../../queries/janitor'
import type { DiskHistory } from '../../queries/diskHistory'
import type { StorageInventory } from '../../queries/storageInventory'
import type { ObservabilitySettings } from '../../queries/observabilitySettings'
import type { ScenarioData } from './scenarios'
import { NO_FIXTURE } from './noFixture'
import { ago, days, hours } from './factories'

const GB = 1024 ** 3

const RESTART: SystemRestartInfo = {
  boot_id: 'boot-dev-0001',
  supported: true,
  pending: false,
}

export const SERVER_PROFILE: ServerProfile = {
  active: 'standard',
  configured: 'standard',
  source: 'default',
  env_var: 'LEVELRAIL_PROFILE',
  pinned_by_env: false,
  restart_required: false,
  recommended: 'standard',
  profiles: [
    {
      id: 'minimal',
      mesh: false,
      plugins: false,
      experimental_features: 0,
      retention_days: 7,
      loopback_agent: true,
      lazy_loops: true,
      posture_recommendations: false,
      sbom_scan: false,
    },
    {
      id: 'standard',
      mesh: true,
      plugins: true,
      experimental_features: 0,
      retention_days: 30,
      loopback_agent: true,
      lazy_loops: false,
      posture_recommendations: true,
      sbom_scan: false,
    },
    {
      id: 'suite',
      mesh: true,
      plugins: true,
      experimental_features: 4,
      retention_days: 90,
      loopback_agent: true,
      lazy_loops: false,
      posture_recommendations: true,
      sbom_scan: true,
    },
  ],
  problems: [],
  needs_confirm: false,
  saved: true,
}

const POLICY: JanitorPolicy = {
  enabled: true,
  dry_run: false,
  interval_minutes: 360,
  disk_free_budget_percent: 15,
  build_cache_budget_mb: 4096,
  build_cache_max_age_hours: 168,
  volume_quarantine_days: 7,
  delete_orphan_volumes: false,
  attempt_retention_days: 30,
  attempt_keep_per_app: 20,
  disabled_stages: [],
}

function janitorRun(): JanitorReport {
  return {
    id: 'jr-1',
    started_at: ago(hours(5)),
    trigger: 'scheduled',
    dry_run: false,
    free_percent: 48,
    pressure: false,
    stages: [
      {
        stage: 'images',
        status: 'ran',
        items: [
          {
            name: 'ghcr.io/acme/storefront-web:old',
            size_bytes: 612 * 1024 ** 2,
            action: 'removed',
          },
        ],
        reclaimed_bytes: 612 * 1024 ** 2,
      },
      {
        stage: 'build_cache',
        status: 'ran',
        items: [],
        reclaimed_bytes: 0,
      },
    ],
    reclaimed_bytes: 612 * 1024 ** 2,
  }
}

function janitor(): JanitorStatus {
  return {
    policy: POLICY,
    free_percent: 48,
    free_bytes: 240 * GB,
    total_bytes: 500 * GB,
    pressure: false,
    last_run: janitorRun(),
    quarantine: [],
    total_reclaimed_bytes: 3 * GB,
  }
}

function diskHistory(): DiskHistory {
  const samples = Array.from({ length: 14 }, (_, i) => ({
    at: ago(days(13 - i)),
    free_bytes: (260 - i * 1.5) * GB,
    total_bytes: 500 * GB,
    images_bytes: (40 + i) * GB,
    containers_bytes: 6 * GB,
    volumes_bytes: 90 * GB,
    build_cache_bytes: (12 + i / 2) * GB,
  }))
  return {
    samples,
    forecast: { days_until_full: 120, basis_days: 14 },
    retention_days: 30,
  }
}

function inventory(data: ScenarioData, node: string): StorageInventory {
  const db = data.databases[0]?.name ?? 'db-main'
  const app = data.apps[0]?.name ?? 'app'
  return {
    node,
    unsupported: false,
    volumes: [
      {
        name: `${db}-data`,
        size_bytes: 8 * GB,
        created_at: ago(days(40)),
        in_use: true,
        owner_app: '',
        database: db,
        is_database: true,
        orphaned: false,
        protected: true,
        protect_reason: 'database',
      },
      {
        name: `${app}-uploads`,
        size_bytes: 2 * GB,
        created_at: ago(days(30)),
        in_use: true,
        owner_app: app,
        is_database: false,
        orphaned: false,
        protected: false,
      },
    ],
    containers: [],
  }
}

const OBSERVABILITY: ObservabilitySettings = {
  external_dashboard_url: '',
  remote_read_path: '/api/v1/prometheus/read',
}

export function systemRead(data: ScenarioData, url: URL): unknown {
  const path = url.pathname.replace(/^\/api\/v1/, '')
  const empty = data.apps.length === 0
  switch (path) {
    case '/system/restart':
      return RESTART
    case '/settings/server-profile':
      return SERVER_PROFILE
    case '/system/janitor':
      return janitor()
    case '/system/janitor/runs':
      return empty ? [] : [janitorRun()]
    case '/system/disk/history':
      return diskHistory()
    case '/system/storage/inventory':
      return empty
        ? {
            node: 'this-server',
            volumes: [],
            containers: [],
            unsupported: false,
          }
        : inventory(data, url.searchParams.get('node') ?? 'this-server')
    case '/settings/observability':
      return OBSERVABILITY
    default:
      return NO_FIXTURE
  }
}
