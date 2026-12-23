// Wire shape of GET /api/v1/node-providers/{id}/hub. Every parser tolerates missing optional blocks so an older server never crashes the page.
export type CredentialState = 'ok' | 'unknown' | 'invalid'
export type BudgetState = 'ok' | 'warning' | 'blocked'

export interface HubServer {
  provisionId: string
  name: string
  region: string
  size: string
  state: string
  hourlyPriceMicros: number
  currency: string
  createdAt: string
  releasedAt: string
  actor: string
  countedInBudget: boolean
}

export interface HubBudget {
  id: string
  scope: string
  limitMicros: number
  usedMicros: number
  warnPercent: number
  state: BudgetState
}

export interface HubActivity {
  kind: string
  outcome: string
  at: string
  actor: string
  message: string
}

export interface ProviderHub {
  provider: {
    id: string
    name: string
    source: string
    summary: string
    docsHome: string
    consoleHome: string
  }
  plugin: {
    installed: boolean
    enabled: boolean
    state: string
    version: string
    signed: boolean
    publisher: string
    updateAvailable: boolean
  } | null
  credential: {
    stored: boolean
    lastVerifiedAt: string
    state: CredentialState
  }
  servers: { items: HubServer[]; nextCursor: string; activeCount: number }
  spend: {
    currency: string
    committedMicros: number
    hourlyBurnMicros: number
    countedServers: number
    unknownOutcomeServers: number
    budgets: HubBudget[]
  }
  activity: HubActivity[]
  actions: {
    canAddServer: boolean
    canRotateCredential: boolean
    canDisconnect: boolean
    canUpdate: boolean
    canUninstall: boolean
  }
}

type Rec = Record<string, unknown>

function rec(v: unknown): Rec {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
    ? (v as Rec)
    : {}
}
const str = (v: unknown): string => (typeof v === 'string' ? v : '')
const num = (v: unknown): number =>
  typeof v === 'number' && Number.isFinite(v) ? v : 0
const bool = (v: unknown): boolean => v === true
const list = (v: unknown): Rec[] => (Array.isArray(v) ? v.map(rec) : [])

function parseServer(r: Rec): HubServer {
  return {
    provisionId: str(r.provision_id),
    name: str(r.name),
    region: str(r.region),
    size: str(r.size),
    state: str(r.state),
    hourlyPriceMicros: num(r.hourly_price_micros),
    currency: str(r.currency),
    createdAt: str(r.created_at),
    releasedAt: str(r.released_at),
    actor: str(r.actor),
    countedInBudget: bool(r.counted_in_budget),
  }
}

function parseBudgetState(v: unknown): BudgetState {
  return v === 'warning' || v === 'blocked' ? v : 'ok'
}

export function parseProviderHub(raw: unknown): ProviderHub {
  const root = rec(raw)
  const provider = rec(root.provider)
  const links = rec(provider.links)
  const plugin = root.plugin ? rec(root.plugin) : null
  const cred = rec(root.credential)
  const servers = rec(root.servers)
  const spend = rec(root.spend)
  const actions = rec(root.actions)
  const credState = cred.state
  return {
    provider: {
      id: str(provider.id),
      name: str(provider.display_name) || str(provider.name),
      source: str(provider.source),
      summary: str(provider.summary),
      docsHome: str(links.docs_home),
      consoleHome: str(links.console_home),
    },
    plugin: plugin
      ? {
          installed: bool(plugin.installed),
          enabled: bool(plugin.enabled),
          state: str(plugin.state),
          version: str(plugin.version),
          signed: bool(plugin.signed),
          publisher: str(plugin.publisher),
          updateAvailable: bool(plugin.update_available),
        }
      : null,
    credential: {
      stored: bool(cred.stored),
      lastVerifiedAt: str(cred.last_verified_at),
      state:
        credState === 'ok' || credState === 'invalid' ? credState : 'unknown',
    },
    servers: {
      items: list(servers.items).map(parseServer),
      nextCursor: str(servers.next_cursor),
      activeCount: num(servers.active_count),
    },
    spend: {
      currency: str(spend.currency),
      committedMicros: num(spend.committed_micros),
      hourlyBurnMicros: num(spend.hourly_burn_micros),
      countedServers: num(spend.counted_servers),
      unknownOutcomeServers: num(spend.unknown_outcome_servers),
      budgets: list(spend.applicable_budgets).map((b) => ({
        id: str(b.id),
        scope: str(b.scope),
        limitMicros: num(b.limit_micros),
        usedMicros: num(b.used_micros),
        warnPercent: num(b.warn_percent),
        state: parseBudgetState(b.state),
      })),
    },
    activity: list(root.activity).map((a) => ({
      kind: str(a.kind),
      outcome: str(a.outcome),
      at: str(a.at),
      actor: str(a.actor),
      message: str(a.message),
    })),
    actions: {
      canAddServer: bool(actions.can_add_server),
      canRotateCredential: bool(actions.can_rotate_credential),
      canDisconnect: bool(actions.can_disconnect),
      canUpdate: bool(actions.can_update),
      canUninstall: bool(actions.can_uninstall),
    },
  }
}

const MICROS = 1_000_000

// Money stays integer micros in state; the float exists only for display.
export function formatMicros(
  micros: number,
  currency: string,
  opts: { precise?: boolean; locale?: string } = {},
): string {
  const amount = micros / MICROS
  try {
    return new Intl.NumberFormat(opts.locale, {
      style: 'currency',
      currency: currency || 'USD',
      maximumFractionDigits: opts.precise ? 4 : 2,
    }).format(amount)
  } catch {
    return `${amount.toFixed(opts.precise ? 4 : 2)} ${currency}`
  }
}

/** Highest-used budget decides the strip, so the worst state is never hidden. */
export function worstBudget(budgets: HubBudget[]): HubBudget | null {
  let best: HubBudget | null = null
  let bestPct = -1
  for (const b of budgets) {
    const pct = budgetPercent(b)
    if (pct > bestPct) {
      best = b
      bestPct = pct
    }
  }
  return best
}

export function budgetPercent(b: HubBudget): number {
  if (b.limitMicros <= 0) return 0
  return Math.min(100, Math.round((b.usedMicros / b.limitMicros) * 100))
}

export type HubSection = 'servers' | 'activity'

// Single place for labels and order so a plugin manifest can supply its own later.
export interface HubPresentation {
  terms: { server: string; servers: string }
  sections: readonly HubSection[]
  /** Brand palette token name, never a color value. */
  accent: string
}

export const DEFAULT_HUB_PRESENTATION: HubPresentation = {
  terms: { server: 'server', servers: 'servers' },
  sections: ['servers', 'activity'],
  accent: 'accent',
}

// ref: 4dfe5c98b0b6
