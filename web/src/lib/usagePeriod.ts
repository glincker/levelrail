import type { UsagePeriod } from '../types/usage'

export const USAGE_PERIODS: UsagePeriod[] = ['mtd', '30d', 'last_month']

export interface UsageSearch {
  period?: UsagePeriod
}

// The default period stays out of the URL so plain /usage links keep working.
export function parseUsageSearch(search: Record<string, unknown>): UsageSearch {
  const period = USAGE_PERIODS.find((p) => p === search.period)
  return period && period !== 'mtd' ? { period } : {}
}

// ref: e0e6dec5b384
