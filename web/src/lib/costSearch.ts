import type {
  CostGranularity,
  CostGroupBy,
  CostPeriod,
} from '../types/costExplorer'

export const COST_GROUPS: CostGroupBy[] = [
  'app',
  'project',
  'tag',
  'node',
  'kind',
]
export const COST_GRANULARITIES: CostGranularity[] = ['daily', 'monthly']
export const COST_PERIODS: CostPeriod[] = ['mtd', '30d', 'last_month']
export const COST_MONTH_CHOICES = [3, 6, 12]

export const DEFAULT_COST_VIEW = {
  group: 'app' as CostGroupBy,
  granularity: 'daily' as CostGranularity,
  period: 'mtd' as CostPeriod,
  months: 6,
}

export type CostSearch = Partial<typeof DEFAULT_COST_VIEW>

export function parseCostSearch(search: Record<string, unknown>): CostSearch {
  const group = COST_GROUPS.find((v) => v === search.group)
  const granularity = COST_GRANULARITIES.find((v) => v === search.granularity)
  const period = COST_PERIODS.find((v) => v === search.period)
  const months = COST_MONTH_CHOICES.find((v) => v === Number(search.months))
  return {
    ...(group ? { group } : {}),
    ...(granularity ? { granularity } : {}),
    ...(period ? { period } : {}),
    ...(months ? { months } : {}),
  }
}

// ref: 41fb2b3ecd0f
