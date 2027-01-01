import type { FleetHealth } from '../../queries/fleetHealth'
// DEV only: firewall edge, costs, pipelines overview and single sign-on reads.
import type { CostMonthly } from '../../queries/costMonthly'
import type {
  FwBan,
  FwBreakdown,
  FwNumbers,
  FwOutcome,
  FwRule,
  FwSeriesPoint,
  FwSettings,
  FwStatus,
  FwTraffic,
} from '../../queries/firewallEdge'
import type { CostExploration, CostBudgets } from '../../types/costExplorer'
import type { CostAnomalies as AnomaliesBody } from '../../queries/costAnomalies'
import type {
  PipelineRunRow,
  PipelineRunRowsPage,
  PipelineSummary,
} from '../../types/pipelineOverview'
import type { SAMLConnection, SSOSettings } from '../../queries/sso'
import type { ScenarioData } from './scenarios'
import { NO_FIXTURE } from './noFixture'
import { ago, hours, minutes } from './factories'

const OUTCOMES: Record<FwOutcome, number> = {
  allowed: 18_400,
  denied: 212,
  challenged: 37,
  logged: 90,
  rate_limited: 14,
}

const ZERO: Record<FwOutcome, number> = {
  allowed: 0,
  denied: 0,
  challenged: 0,
  logged: 0,
  rate_limited: 0,
}

function fwStatus(empty: boolean): FwStatus {
  return {
    active: !empty,
    attack_mode: { active: false, challenge: false },
    rules_total: empty ? 0 : 2,
    rules_enabled: empty ? 0 : 2,
    bot_mode: 'log',
    ai_bot_mode: 'off',
    bans_enabled: true,
    bans: empty ? 0 : 1,
    geo_active: false,
    range: '24h',
    totals: empty ? ZERO : OUTCOMES,
    reasons: empty ? [] : [{ reason: 'rule:block-scanners', count: 212 }],
    classes: fwNumbers(empty ? 0 : 18_753).classes,
    attack_suggestion: {
      suggested: false,
      per_minute: 0,
      threshold: 600,
      window_minutes: 5,
    },
    retention: {
      chart_hours: 24,
      top_minutes: 60,
      in_memory_only: true,
      top_capacity: 500,
      ban_duration: '1h',
      ban_strikes: 5,
      ban_window: '10m',
    },
  }
}

function fwNumbers(requests: number, cached = 0): FwNumbers {
  const part = (share: number) => Math.round(requests * share)
  return {
    requests,
    blocked: part(0.02),
    bots: part(0.11),
    errors: part(0.004),
    client_errors: part(0.01),
    classes: {
      page: part(0.3),
      api: part(0.25),
      asset: part(0.3),
      bot: part(0.11),
      monitor: part(0.04),
      prefetch: 0,
      ignored: 0,
      other: 0,
    },
    cached,
    origin: requests - part(0.02) - cached,
    cache_hit_rate: cached > 0 ? 0.78 : 0,
  }
}

function fwBreakdown(data: ScenarioData): FwBreakdown {
  const apps = data.apps.slice(0, 5).map((a, i) => {
    const requests = 9_000 - i * 1_700
    const cached = i === 0 ? 4_200 : 0
    return {
      app: a.name,
      cache_enabled: i === 0,
      domains: [
        {
          domain: `${a.name}.example.com`,
          cache_enabled: i === 0,
          ...fwNumbers(requests, cached),
        },
      ],
      ...fwNumbers(requests, cached),
    }
  })
  const quiet = apps.length === 0
  return {
    range: '24h',
    from: ago(hours(24)),
    totals: fwNumbers(quiet ? 0 : 18_753, quiet ? 0 : 4_200),
    apps,
    platform: quiet
      ? undefined
      : {
          cache_enabled: false,
          domains: [
            {
              domain: 'levelrail.example.com',
              part: 'dashboard',
              cache_enabled: false,
              ...fwNumbers(2_400),
            },
          ],
          ...fwNumbers(2_400),
        },
    unknown: quiet
      ? undefined
      : { cache_enabled: false, domains: [], ...fwNumbers(310) },
    dashboard_on_edge: !quiet,
    limited: false,
  }
}

function fwSeries(empty: boolean): FwSeriesPoint[] {
  if (empty) return []
  return Array.from({ length: 24 }, (_, i) => ({
    time: ago(hours(23 - i)),
    counts: {
      allowed: 700 + i * 12,
      denied: 6 + (i % 5),
      challenged: i % 3,
      logged: 3,
      rate_limited: i % 7 === 0 ? 2 : 0,
    },
  }))
}

function fwTraffic(empty: boolean): FwTraffic {
  const rows = empty
    ? []
    : [
        { key: '203.0.113.7', count: 412, sparkline: [3, 5, 8, 4, 6, 9] },
        { key: '198.51.100.23', count: 188, sparkline: [1, 2, 2, 4, 3, 5] },
      ]
  return {
    window_minutes: 60,
    approximate: false,
    tables: {
      ip: rows,
      denied_ip: rows.slice(0, 1),
      user_agent: empty
        ? []
        : [{ key: 'curl/8.4', count: 120, sparkline: [1, 2, 3] }],
      path: empty
        ? []
        : [{ key: '/wp-login.php', count: 90, sparkline: [2, 4, 1] }],
      host: [],
    },
  }
}

const RULES: FwRule[] = [
  {
    id: 'fw-1',
    name: 'block-scanners',
    note: 'Common probe paths',
    enabled: true,
    position: 1,
    action: 'deny',
    conditions: [{ field: 'path', op: 'starts_with', value: '/wp-' }],
    created_at: ago(hours(240)),
    hits: { total: 212, last_hit_at: ago(minutes(4)), sparkline: [4, 6, 3, 9] },
  },
  {
    id: 'fw-2',
    name: 'rate-limit-login',
    enabled: true,
    position: 2,
    action: 'rate_limit',
    rate_count: 20,
    rate_window_seconds: 60,
    conditions: [{ field: 'path', op: 'equals', value: '/login' }],
    created_at: ago(hours(120)),
    hits: { total: 14, last_hit_at: ago(hours(2)), sparkline: [0, 1, 0, 2] },
  },
]

const BANS: FwBan[] = [
  {
    ip: '203.0.113.7',
    reason: 'repeated denied requests',
    started: ago(minutes(20)),
    ends: new Date(Date.now() + minutes(40)).toISOString(),
    hits: 38,
  },
]

const FW_SETTINGS: FwSettings = {
  bot_mode: 'log',
  ai_bot_mode: 'off',
  ai_bot_agents: [],
  bans_enabled: true,
  attack_challenge: false,
  default_ai_bot_agents: ['GPTBot', 'CCBot'],
  max_ai_bot_agents: 50,
  verified_bots: true,
  verified_clients: [],
  default_verified_clients: [],
  max_verified_clients: 20,
  scanner_mode: 'suggest',
  scanner_paths: [],
  default_scanner_paths: ['/.env', '/wp-login.php'],
  max_scanner_paths: 100,
}

function costExplore(data: ScenarioData, url: URL): CostExploration {
  const monthly = url.searchParams.get('granularity') === 'monthly'
  const buckets = monthly
    ? ['Oct', 'Nov', 'Dec']
    : Array.from({ length: 7 }, (_, i) => ago(hours(24 * (6 - i))).slice(0, 10))
  const names = data.apps.slice(0, 3).map((a) => a.name)
  const series = names.map((key, i) => {
    const values = buckets.map((_, b) => 4 + i * 2 + b)
    return {
      key,
      total: values.reduce((a, b) => a + b, 0),
      previous: 20 + i,
      delta: 3,
      delta_pct: 12,
      values,
    }
  })
  const total = series.reduce((a, s) => a + s.total, 0)
  return {
    group_by: (url.searchParams.get('group_by') ??
      'app') as CostExploration['group_by'],
    granularity: monthly ? 'monthly' : 'daily',
    currency: 'USD',
    period: { from: ago(hours(24 * 30)), to: new Date().toISOString() },
    buckets,
    trend: buckets.map((_, b) => 12 + b),
    total,
    previous: total - 6,
    delta_pct: 8,
    series,
    movers: series.slice(0, 1),
    labels: {},
    forecast: {
      spent: total,
      mid: total * 1.4,
      low: total * 1.2,
      high: total * 1.6,
      confidence: 'medium',
      samples: 14,
    },
    servers: [],
    configured: names.length > 0,
    telemetry_available: names.length > 0,
    generated_at: new Date().toISOString(),
  }
}

const COST_BUDGETS: CostBudgets = { budgets: [], currency: 'USD' }

function pipelineSummary(empty: boolean): PipelineSummary {
  return {
    running: 0,
    succeeded_24h: empty ? 0 : 6,
    failed_24h: empty ? 0 : 1,
    cancelled_24h: 0,
    waiting_approval: 0,
    held: 0,
    success_rate_24h: empty ? null : 0.86,
  }
}

// Matches the summary counts, and honors the overview filters.
function pipelineRuns(
  data: ScenarioData,
  q: URLSearchParams,
): PipelineRunRowsPage {
  const rows = data.apps.slice(0, 7).map((a, i): PipelineRunRow => ({
    id: `run-${String(i + 1)}`,
    app: a.name,
    pipeline: i % 2 ? 'test' : 'deploy',
    number: 20 - i,
    status: i === 2 ? 'failed' : 'succeeded',
    trigger: i % 3 === 0 ? 'manual' : 'push',
    ref: 'main',
    short_sha: `a1b2c${String(i)}d`,
    created_at: new Date(Date.now() - (i + 1) * 3600_000).toISOString(),
    duration_seconds: 60 + i * 17,
    approval_pending: false,
    hold_pending: false,
    can_decide: false,
  }))
  const match = (key: 'app' | 'pipeline' | 'status' | 'trigger', v: string) =>
    !q.get(key) || q.get(key) === v
  return {
    runs: rows.filter(
      (r) =>
        match('app', r.app) &&
        match('pipeline', r.pipeline) &&
        match('status', r.status) &&
        match('trigger', r.trigger),
    ),
  }
}

const SSO_SETTINGS: SSOSettings = {
  enforce_sso: false,
  sp_certificate: '',
  base_url: 'https://levelrail.example.com',
  master_key_missing: false,
  scim_base_url: 'https://levelrail.example.com/scim/v2',
  scim_default_role_id: 'viewer',
}

const SAML: SAMLConnection[] = []

export function opsRead(data: ScenarioData, url: URL): unknown {
  const path = url.pathname.replace(/^\/api\/v1/, '')
  const empty = data.apps.length === 0
  switch (path) {
    case '/fleet/health': {
      const health: FleetHealth = {
        window: url.searchParams.get('window') === '7d' ? '7d' : '24h',
        since: ago(minutes(24 * 60)),
        until: ago(minutes(0)),
        bucket_seconds: 3600,
        apps: [],
        truncated: false,
      }
      return health
    }
    case '/firewall/edge/status':
      return fwStatus(empty)
    case '/firewall/edge/breakdown':
      return fwBreakdown(data)
    case '/firewall/edge/series':
      return fwSeries(empty)
    case '/firewall/edge/traffic':
      return fwTraffic(empty)
    case '/firewall/edge/rules':
      return empty ? [] : RULES
    case '/firewall/edge/bans':
      return empty ? [] : BANS
    case '/firewall/edge/settings':
      return FW_SETTINGS
    case '/costs/explore':
      return costExplore(data, url)
    case '/costs/monthly':
      return {
        month: '2026-11',
        currency: 'USD',
        total: 0,
        projects: [],
      } satisfies CostMonthly
    case '/costs/budgets':
      return COST_BUDGETS
    case '/costs/anomalies':
      return {
        anomalies: [],
        currency: 'USD',
        multiplier: 2,
        min_amount: 5,
        baseline_days: 14,
        days: Number(url.searchParams.get('days') ?? 7) || 7,
      } satisfies AnomaliesBody
    case '/pipelines/summary':
      return pipelineSummary(empty)
    case '/pipeline-runs': {
      return pipelineRuns(data, url.searchParams)
    }
    case '/sso/settings':
      return SSO_SETTINGS
    case '/sso/saml/connections':
      return SAML
    case '/sso/group-mappings':
      return { mappings: [] }
    case '/sso/scim/tokens':
      return []
    default:
      return NO_FIXTURE
  }
}
