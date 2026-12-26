// Kept apart from queries/auditLog so the route's search validator stays on first load.
export const AUDIT_RANGES = ['1h', '24h', '7d', '30d'] as const
export type AuditRange = (typeof AUDIT_RANGES)[number]

const RANGE_MS: Record<AuditRange, number> = {
  '1h': 3_600_000,
  '24h': 86_400_000,
  '7d': 604_800_000,
  '30d': 2_592_000_000,
}

export function isAuditRange(value: unknown): value is AuditRange {
  return AUDIT_RANGES.some((r) => r === value)
}

export const CUSTOM_RANGE = 'custom'

const DAY_RE = /^\d{4}-\d{2}-\d{2}$/

export function isDay(value: unknown): value is string {
  return typeof value === 'string' && DAY_RE.test(value)
}

// Local calendar days to RFC3339 bounds; `until` is exclusive, so it is the next midnight.
export function boundsForDays(from?: string, to?: string) {
  const midnight = (day: string | undefined, addDays: number) => {
    if (!isDay(day)) return undefined
    const d = new Date(`${day}T00:00:00`)
    if (Number.isNaN(d.getTime())) return undefined
    d.setDate(d.getDate() + addDays)
    return d.toISOString()
  }
  return { since: midnight(from, 0), until: midnight(to, 1) }
}

// Filters that arrive by link or toggle go back into the URL so a reload keeps them.
export function linkFilterSearch(f: {
  agent?: string
  agentId?: string
  action?: string
  path?: string
}) {
  return {
    agent: f.agent,
    agent_id: f.agentId,
    action: f.action,
    path: f.path,
  }
}

// Resolved at fetch time so "last 24h" stays relative to when the user applies it.
export function sinceForRange(
  range: AuditRange | undefined,
): string | undefined {
  return range
    ? new Date(Date.now() - RANGE_MS[range]).toISOString()
    : undefined
}

// ref: 07d52f8fa042
