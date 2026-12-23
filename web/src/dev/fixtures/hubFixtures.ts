// DEV only: generic provider hub reads and the hubs index rows, shaped like the API.
import type { AreaRead } from './noFixture'
import { NO_FIXTURE } from './noFixture'
import type { ScenarioData } from './scenarios'

type Row = Record<string, unknown>

const HOUR = 3600_000
const ago = (ms: number) => new Date(Date.now() - ms).toISOString()
const MICROS = 1_000_000

const HUB_PATH = /^\/api\/v1\/node-providers\/([^/]+)\/hub$/
const CONNECTED_HUBS = [
  'cloudflare',
  'hetzner',
  'digitalocean',
  'aws',
  'aliyun',
]

function server(id: string, name: string, state: string, over: Row = {}): Row {
  return {
    provision_id: id,
    node_id: state === 'unknown_outcome' ? '' : `node-${id}`,
    name,
    region: 'fr-par-1',
    size: 'DEV1-S',
    state,
    hourly_price_micros: 17_000,
    currency: 'EUR',
    monthly_estimate_micros: 12_410_000,
    created_at: ago(30 * HOUR),
    actor: 'dana.whitfield@example.com',
    counted_in_budget: true,
    ...over,
  }
}

function activity(): Row[] {
  return [
    {
      kind: 'server.create',
      outcome: 'ok',
      at: ago(30 * HOUR),
      actor: 'dana.whitfield@example.com',
      message: 'Created web-1 in fr-par-1',
    },
    {
      kind: 'server.create',
      outcome: 'unknown',
      at: ago(2 * HOUR),
      actor: 'dana.whitfield@example.com',
      message: 'Provider did not confirm batch-2, outcome unknown',
    },
    {
      kind: 'credential.verify',
      outcome: 'ok',
      at: ago(HOUR),
      actor: 'system',
      message: 'Credential verified',
    },
    {
      kind: 'server.release',
      outcome: 'failed',
      at: ago(5 * HOUR),
      actor: 'dana.whitfield@example.com',
      message:
        'Release of old-worker failed: provider rate limited the request',
    },
  ]
}

// The catalog fixture ships Alibaba Cloud as aliyun; the short id resolves to it.
const HUB_ALIAS: Record<string, string> = { alibaba: 'aliyun' }

function hubBody(data: ScenarioData, rawId: string, cursor: string): Row {
  const id = HUB_ALIAS[rawId] ?? rawId
  const empty = data.providerCatalog.length === 0
  const viewer = data.users[0]?.role === 'viewer'
  const entry = data.providerCatalog.find((r) => r.id === id)
  const rich = !empty && id === 'scaleway'
  const stored = !empty && (rich || CONNECTED_HUBS.includes(id))
  const plugin = entry?.source === 'plugin'
  const items = !rich
    ? []
    : cursor
      ? [server('pv-3', 'batch-2', 'unknown_outcome')]
      : [
          server('pv-1', 'web-1', 'running'),
          server('pv-2', 'worker-1', 'running', { size: 'DEV1-M' }),
        ]
  return {
    provider: {
      id,
      name: typeof entry?.name === 'string' ? entry.name : id,
      source: typeof entry?.source === 'string' ? entry.source : 'builtin',
      summary: typeof entry?.summary === 'string' ? entry.summary : '',
      links: entry?.links ?? {},
      scopes: entry?.scopes ?? [],
    },
    plugin: plugin
      ? {
          installed: true,
          enabled: true,
          state: 'running',
          version: '0.4.2',
          digest_short: 'a1b2c3d4e5f6',
          signed: id === 'scaleway',
          publisher: 'Levelrail',
          update_available: false,
        }
      : null,
    credential: {
      stored,
      last_verified_at: stored ? ago(HOUR) : null,
      state: stored ? 'ok' : 'unknown',
    },
    servers: {
      items,
      active_count: rich ? 3 : 0,
      ...(rich && !cursor ? { next_cursor: 'page-2' } : {}),
    },
    spend: {
      currency: 'EUR',
      committed_micros: rich ? 9 * MICROS + 360_000 : 0,
      hourly_burn_micros: rich ? 34_000 : 0,
      counted_servers: rich ? 3 : 0,
      unknown_outcome_servers: rich ? 1 : 0,
      applicable_budgets: rich
        ? [
            {
              id: 'bud-1',
              scope: 'provider',
              limit_micros: 12 * MICROS,
              used_micros: 9 * MICROS + 360_000,
              warn_percent: 75,
              state: 'warning',
            },
          ]
        : [],
    },
    activity: rich ? activity() : [],
    actions: {
      can_add_server: stored && !viewer,
      can_rotate_credential: stored && !viewer,
      can_disconnect: stored && !viewer,
      can_update: plugin === true && !viewer,
      can_uninstall: plugin === true && !viewer,
    },
  }
}

function hubRows(data: ScenarioData): Row[] {
  const empty = data.providerCatalog.length === 0
  return CONNECTED_HUBS.map((id) => ({
    id,
    connected: !empty,
    status: empty ? 'disconnected' : 'ok',
    checked_at: ago(5 * 60_000),
    features: empty ? [] : ['inventory'],
  }))
}

function budgetRead(data: ScenarioData, path: string): unknown {
  const rich = data.providers.length > 0
  const row = {
    id: 'bud-1',
    scope_type: 'instance',
    scope_id: '',
    provider: 'scaleway',
    period: 'month',
    amount: '12',
    currency: 'EUR',
    enforcement: 'lock',
    warn_threshold_percent: 75,
    version: 3,
  }
  if (path === '/api/v1/spend-budgets') return { items: rich ? [row] : [] }
  return {
    note: '',
    scopes: rich
      ? [
          {
            budget_id: 'bud-1',
            scope_type: 'instance',
            scope_id: '',
            provider: 'scaleway',
            amount: '12',
            currency: 'EUR',
            committed: '9.36',
            remaining: '2.64',
            percent: 78,
            state: 'warning',
            enforcement: 'lock',
            version: 3,
            unpriced_servers: 0,
            servers: [],
          },
        ]
      : [],
  }
}

const READINESS_PATH = /^\/api\/v1\/node-providers\/([^/]+)\/readiness$/

const CAP_IDS = [
  'servers_create_delete',
  'account_network_prepare',
  'sizes_prices',
  'billing_read',
  'remote_setup',
  'object_storage',
]

function cap(id: string, state: string): Row {
  const lacking = state === 'off' || state === 'partial'
  return {
    id,
    label_key: `capabilities.label.${id}`,
    state,
    needs: lacking ? [`${id.replace(/_/g, ':')}:write`] : [],
    unlocked_by: lacking ? ['ECSFullAccess'] : [],
  }
}

/** ?caps=off or ?caps=full on the page URL picks the variant; the default is partial. */
export function capabilityFixture(search = ''): Row[] {
  const mode = new URLSearchParams(search).get('caps')
  if (mode === 'off') return CAP_IDS.map((id) => cap(id, 'off'))
  if (mode === 'full') return CAP_IDS.map((id) => cap(id, 'enabled'))
  return CAP_IDS.map((id) =>
    cap(
      id,
      id === 'billing_read'
        ? 'off'
        : id === 'object_storage'
          ? 'unknown'
          : 'enabled',
    ),
  )
}

export const hubRead: AreaRead = (data, url) => {
  if (READINESS_PATH.test(url.pathname) && data.providerCatalog.length > 0)
    return { capabilities: capabilityFixture(globalThis.location?.search) }
  if (
    url.pathname === '/api/v1/spend-budgets' ||
    url.pathname === '/api/v1/spend-budgets/summary'
  )
    return budgetRead(data, url.pathname)
  if (url.pathname === '/api/v1/hubs') return { hubs: hubRows(data) }
  const m = HUB_PATH.exec(url.pathname)
  if (!m) return NO_FIXTURE
  return hubBody(
    data,
    decodeURIComponent(m[1] ?? ''),
    url.searchParams.get('cursor') ?? '',
  )
}
