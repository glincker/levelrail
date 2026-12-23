// DEV only: app env checks, team members, node health, images and fixes.
import type { EnvChange, EnvFinding } from '../../queries/envHealth'
import type { EnvContract, EnvContractCheck } from '../../queries/envContract'
import type { EnvRevision } from '../../queries/envRevisions'
import type { ImageInventory } from '../../queries/imageInventory'
import type { TeamMemberResource } from '../../queries/teams'
import type { ReconcileCondition } from '../../types/deploy'
import type { ScenarioData } from './scenarios'
import { NO_FIXTURE } from './noFixture'
import { ago, days, hours } from './factories'

function envCheck(): { findings: EnvFinding[] } {
  return { findings: [] }
}

function envHistory(): { changes: EnvChange[] } {
  return {
    changes: [
      {
        id: 2,
        at: ago(hours(30)),
        actor: 'dana',
        key: 'LOG_LEVEL',
        action: 'changed',
        source: 'dashboard',
      },
      {
        id: 1,
        at: ago(days(6)),
        actor: 'dana',
        key: 'DATABASE_URL',
        action: 'added',
        source: 'dashboard',
      },
    ],
  }
}

const ENV_CONTRACT: EnvContract = {
  mode: 'warn',
  rules: [
    {
      key: 'DATABASE_URL',
      required: true,
      format: 'url',
      secret: true,
      source: 'dashboard',
    },
  ],
}

const ENV_CHECK: EnvContractCheck = { violations: [], mode: 'warn' }

function revisions(): { revisions: EnvRevision[] } {
  return {
    revisions: [
      {
        rev: 2,
        at: ago(hours(30)),
        actor: 'dana',
        names: ['LOG_LEVEL', 'DATABASE_URL'],
      },
      { rev: 1, at: ago(days(6)), actor: 'dana', names: ['DATABASE_URL'] },
    ],
  }
}

function members(data: ScenarioData): TeamMemberResource[] {
  return data.users.map((u, i) => ({
    user_id: u.id,
    email: u.email,
    display_name: u.display_name,
    role: i === 0 ? 'owner' : 'developer',
    created_at: ago(days(40 - i)),
  }))
}

function nodeHealth(): ReconcileCondition[] {
  return [
    {
      Type: 'Ready',
      Status: 'True',
      Reason: 'AgentConnected',
      Message: 'The node agent is reporting.',
      LastTransitionTime: ago(hours(12)),
    },
  ]
}

function images(data: ScenarioData, node: string): ImageInventory {
  const apps = data.apps.slice(0, 2)
  const list = apps.map((a, i) => ({
    id: `sha256:dev${String(i).padStart(4, '0')}`,
    tags: [`ghcr.io/acme/${a.name}:latest`],
    size_bytes: (300 + i * 120) * 1024 ** 2,
    shared_bytes: 80 * 1024 ** 2,
    containers: 1,
    created_at: ago(days(2 + i)),
    apps: [{ app: a.name, role: 'live' as const, at: ago(days(2 + i)) }],
    protected: true,
    protect_reason: 'live',
    unmanaged: false,
    in_use: true,
    removable: false,
  }))
  const size = list.reduce((n, i) => n + i.size_bytes, 0)
  return {
    node,
    images: list,
    totals: {
      count: list.length,
      size_bytes: size,
      reclaimable_bytes: 0,
      protected_count: list.length,
      unmanaged_unused_count: 0,
      unmanaged_unused_bytes: 0,
      app_images: list.length,
      other_images: 0,
    },
    retention: { keep_per_app: 3, min_age_hours: 24 },
    signatures: { mode: 'off', configured: false },
  }
}

export function appFleetRead(data: ScenarioData, url: URL): unknown {
  const path = url.pathname.replace(/^\/api\/v1/, '')
  const env = /^\/apps\/([^/]+)\/env\/([^/]+)$/.exec(path)
  if (env) {
    switch (env[2]) {
      case 'check':
        return envCheck()
      case 'history':
        return envHistory()
      case 'contract':
        return ENV_CONTRACT
      case 'revisions':
        return revisions()
      default:
        return NO_FIXTURE
    }
  }
  if (/^\/apps\/[^/]+\/env\/contract\/check$/.test(path)) return ENV_CHECK
  const team = /^\/teams\/([^/]+)\/members$/.exec(path)
  if (team) return members(data)
  if (/^\/nodes\/[^/]+\/health$/.test(path)) return nodeHealth()
  if (path === '/images')
    return images(data, url.searchParams.get('node') ?? 'local')
  if (path === '/fixes') return []
  return NO_FIXTURE
}
