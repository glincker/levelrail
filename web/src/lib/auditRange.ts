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

// Resolved at fetch time so "last 24h" stays relative to when the user applies it.
export function sinceForRange(
  range: AuditRange | undefined,
): string | undefined {
  return range
    ? new Date(Date.now() - RANGE_MS[range]).toISOString()
    : undefined
}

// ref: 07d52f8fa042
