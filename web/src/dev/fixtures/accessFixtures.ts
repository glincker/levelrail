// DEV only: tokens, roles and incidents. Token ids and prefixes are masked, never real.
import type { RoleResource } from '../../queries/roles'
import type { Incident } from '../../types/incident'
import type { TokenResource } from '../../types/token'
import type {
  ServedToken,
  StatusCounts,
  TokenGroupsPage,
  TokenPage,
} from '../../types/tokenList'
import type { ScenarioData } from './scenarios'
import { NO_FIXTURE } from './noFixture'
import { ago, ahead, days, hours, minutes } from './factories'

const ROLES: RoleResource[] = [
  {
    id: 'owner',
    name: 'Owner',
    description: 'Full access to everything.',
    abilities: ['root'],
    builtin: true,
    visibility: 'all',
    user_count: 1,
  },
  {
    id: 'operator',
    name: 'Operator',
    description: 'Deploy and change apps, no secrets.',
    abilities: ['read', 'write', 'deploy'],
    builtin: true,
    visibility: 'all',
    user_count: 1,
  },
  {
    id: 'viewer',
    name: 'Viewer',
    description: 'Read only.',
    abilities: ['read'],
    builtin: true,
    visibility: 'all',
    user_count: 1,
  },
]

function tokens(): ServedToken[] {
  const base: TokenResource[] = [
    {
      id: 'tok_dev_ci01',
      name: 'ci-deploy (lr_dev_xxxx)',
      abilities: ['read', 'deploy'],
      access: 'can_change',
      created_at: ago(days(20)),
      last_used_at: ago(minutes(12)),
      expires_at: ahead(days(70)),
      last_ip: '203.0.113.10',
    },
    {
      id: 'tok_dev_agent',
      name: 'assistant (lr_dev_xxxx)',
      abilities: ['read'],
      access: 'read_only',
      agent: { name: 'assistant', description: 'Read only helper' },
      created_at: ago(days(5)),
      last_used_at: ago(hours(2)),
      expires_at: ahead(days(25)),
    },
    {
      id: 'tok_dev_old',
      name: 'old laptop (lr_dev_xxxx)',
      abilities: ['read'],
      created_at: ago(days(200)),
      last_used_at: ago(days(120)),
      expires_at: ago(days(30)),
    },
  ]
  return base.map((t) => ({
    ...t,
    status:
      t.expires_at && Date.parse(t.expires_at) < Date.now()
        ? 'expired'
        : 'active',
  }))
}

function counts(rows: ServedToken[]): StatusCounts {
  const c: StatusCounts = { active: 0, expiring: 0, expired: 0, revoked: 0 }
  for (const r of rows) c[r.status] += 1
  return c
}

function tokenPage(url: URL, empty: boolean): TokenPage | TokenGroupsPage {
  const rows = empty ? [] : tokens()
  if (url.searchParams.get('groups')) {
    return {
      groups: rows.map((r) => ({
        name: r.name,
        count: 1,
        active: r.status === 'active' ? 1 : 0,
        expiring: 0,
        expired: r.status === 'expired' ? 1 : 0,
        oldest_created: r.created_at,
        newest_last_used: r.last_used_at,
      })),
      total: rows.length,
      counts_by_status: counts(rows),
    }
  }
  const limit = Number(url.searchParams.get('limit') ?? 0)
  return {
    items: limit > 0 ? rows.slice(0, limit) : rows,
    total: rows.length,
    counts_by_status: counts(rows),
  }
}

function incidents(data: ScenarioData): Incident[] {
  const app = data.apps[0]?.name ?? 'app'
  return [
    {
      id: 'inc-1',
      title: `Elevated errors on ${app}`,
      status: 'resolved',
      impact: 'minor',
      source: 'alert',
      internal_state: 'resolved',
      published: true,
      published_at: ago(days(3)),
      updated_at: ago(days(3) - hours(1)),
      starts_at: ago(days(3) + hours(2)),
      acknowledged_at: ago(days(3) + hours(1)),
      acknowledged_by: 'dana',
      internal_resolved_at: ago(days(3)),
      timeline: [
        {
          status: 'investigating',
          body: 'Looking into a spike in 5xx responses.',
          visibility: 'public',
          author: 'dana',
          created_at: ago(days(3) + hours(2)),
        },
        {
          status: 'resolved',
          body: 'A bad deploy was rolled back.',
          visibility: 'public',
          author: 'dana',
          created_at: ago(days(3)),
        },
      ],
    },
  ]
}

export function accessRead(data: ScenarioData, url: URL): unknown {
  const path = url.pathname.replace(/^\/api\/v1/, '')
  const empty = data.apps.length === 0
  switch (path) {
    case '/roles':
      return ROLES
    case '/auth/tokens':
      return url.searchParams.size > 0
        ? tokenPage(url, empty)
        : empty
          ? []
          : tokens()
    case '/incidents':
      return empty ? [] : incidents(data)
    default:
      return NO_FIXTURE
  }
}
