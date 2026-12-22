// Parses the permission matrix the server returns; tolerant of absence and unknown ids or states.
export type CapabilityState = 'enabled' | 'partial' | 'off' | 'unknown'

export const KNOWN_CAPABILITY_IDS = [
  'servers_create_delete',
  'account_network_prepare',
  'sizes_prices',
  'billing_read',
  'remote_setup',
  'object_storage',
] as const

export interface Capability {
  id: string
  labelKey: string
  state: CapabilityState
  needs: string[]
  unlockedBy: string[]
}

const STATES: readonly CapabilityState[] = ['enabled', 'partial', 'off']

function strings(v: unknown): string[] {
  return Array.isArray(v)
    ? v.filter((x): x is string => typeof x === 'string' && x !== '')
    : []
}

function parseOne(v: unknown): Capability | null {
  if (typeof v !== 'object' || v === null) return null
  const r = v as Record<string, unknown>
  if (typeof r.id !== 'string' || r.id === '') return null
  const state = STATES.find((s) => s === r.state) ?? 'unknown'
  return {
    id: r.id,
    labelKey: typeof r.label_key === 'string' ? r.label_key : '',
    state,
    needs: strings(r.needs),
    unlockedBy: strings(r.unlocked_by),
  }
}

/** Accepts the bare array, or an object carrying `capabilities`; anything else is an empty matrix. */
export function parseCapabilities(raw: unknown): Capability[] {
  const list =
    Array.isArray(raw) || raw == null
      ? raw
      : (raw as Record<string, unknown>).capabilities
  if (!Array.isArray(list)) return []
  return list.flatMap((x) => {
    const c = parseOne(x)
    return c ? [c] : []
  })
}

export function capabilitySummary(caps: Capability[]): {
  enabled: number
  total: number
  attention: boolean
} {
  return {
    enabled: caps.filter((c) => c.state === 'enabled').length,
    total: caps.length,
    attention: caps.some((c) => c.state === 'partial' || c.state === 'off'),
  }
}

export function capabilityState(
  caps: Capability[],
  id: string,
): CapabilityState | null {
  return caps.find((c) => c.id === id)?.state ?? null
}

/** Only a definite 'off' blocks creating servers; unknown, partial or absent never does. */
export function createServersBlocked(caps: Capability[]): boolean {
  return capabilityState(caps, 'servers_create_delete') === 'off'
}

export function createServersWarning(caps: Capability[]): boolean {
  return capabilityState(caps, 'servers_create_delete') === 'partial'
}

// ref: 64571b7d031f
