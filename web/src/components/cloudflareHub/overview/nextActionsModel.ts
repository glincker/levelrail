import type { Tunnel } from '../../../queries/cloudflareTunnels'
import type { CloudflareZone } from '../../../queries/cloudflareZones'
import type { DnsFocus } from '../tabRegistry'
import type { Tone } from './overviewTone'

export type NextActionKey =
  | 'permissions'
  | 'unmapped'
  | 'tunnelDown'
  | 'tunnelNoRoute'
  | 'cnameMissing'
  | 'zonePending'
  | 'sslWeak'
  | 'devMode'
  | 'certs'
  | 'drift'

export interface NextAction {
  key: NextActionKey
  tone: Tone
  count: number
  // First affected name, shown so the line is about this account.
  name: string
  tab?: string
  focus?: DnsFocus
}

export interface NextActionInput {
  missingScopes: string[]
  unmapped: string[]
  tunnels: readonly Tunnel[]
  zones: readonly CloudflareZone[]
  expiringCerts: string[]
  drift: number
}

const RANK: Record<Tone, number> = {
  danger: 0,
  warning: 1,
  neutral: 2,
  success: 3,
}

export function nextActions(input: NextActionInput): NextAction[] {
  const out: NextAction[] = []
  const add = (
    key: NextActionKey,
    tone: Tone,
    names: readonly string[],
    tab?: string,
    focus?: DnsFocus,
  ) => {
    const name = names[0]
    if (name === undefined) return
    out.push({ key, tone, count: names.length, name, tab, focus })
  }
  add('permissions', 'danger', input.missingScopes, 'token')
  add('unmapped', 'warning', input.unmapped)
  const managed = input.tunnels.filter((t) => t.managed)
  const down = managed.filter((t) => t.status !== 'healthy')
  add(
    'tunnelDown',
    'danger',
    down.map((t) => t.name),
    'tunnels',
    { id: down[0]?.id },
  )
  const bare = managed.filter(
    (t) => t.status === 'healthy' && t.hostnames.length === 0,
  )
  add(
    'tunnelNoRoute',
    'neutral',
    bare.map((t) => t.name),
    'tunnels',
    { id: bare[0]?.id },
  )
  add(
    'cnameMissing',
    'warning',
    managed.flatMap((t) =>
      t.hostnames.filter((h) => h.cname_ok === false).map((h) => h.hostname),
    ),
    'tunnels',
  )
  const zoneNames = (keep: (z: CloudflareZone) => boolean) =>
    input.zones.filter(keep).map((z) => z.name)
  add(
    'zonePending',
    'warning',
    zoneNames((z) => z.status !== 'active'),
    'zones',
  )
  add(
    'sslWeak',
    'warning',
    zoneNames(
      (z) => z.settings?.ssl === 'flexible' || z.settings?.ssl === 'off',
    ),
    'zones',
  )
  add(
    'devMode',
    'neutral',
    zoneNames((z) => z.settings?.development_mode === 'on'),
    'zones',
  )
  add('certs', 'warning', input.expiringCerts, 'certificates')
  if (input.drift > 0) {
    out.push({
      key: 'drift',
      tone: 'warning',
      count: input.drift,
      name: '',
      tab: 'drift',
    })
  }
  return out.sort((a, b) => RANK[a.tone] - RANK[b.tone])
}

// ref: a0a111dba84f
