import { decimalToMicros, hourlyFromMonthly } from '@/lib/spendMoney'
import { useSpendSummary, type SpendSummaryRow } from '@/queries/spendBudgets'
import type { NodeProviderSizeResource } from '@/types/nodeProvision'

export interface BudgetGuidanceState {
  monthlyMicros: number | null
  hourlyMicros: number | null
  currency: string
  row: SpendSummaryRow | null
  blocked: boolean
  over: boolean
}

// Guidance only: the server enforces the budget again when the server is created.
export function useBudgetGuidance(
  provider: string | null,
  size: NodeProviderSizeResource | undefined,
): BudgetGuidanceState {
  const summary = useSpendSummary().data ?? []
  const monthlyMicros = size?.price_monthly
    ? decimalToMicros(size.price_monthly)
    : null
  const currency = size?.currency ?? ''
  // An empty provider is an all-provider budget, so it applies to every choice.
  const rows = summary.filter(
    (r) =>
      (r.provider === '' || r.provider === provider) &&
      r.state !== 'unset' &&
      (!currency || r.currency === currency),
  )
  const exceeds = (r: SpendSummaryRow) =>
    monthlyMicros !== null &&
    r.amountMicros > 0 &&
    r.remainingMicros < monthlyMicros
  // Mirrors the server: anything but warn locks. No price can only be judged once locked.
  const blocks = (r: SpendSummaryRow) =>
    r.applies &&
    r.enforcement !== 'warn' &&
    (exceeds(r) ||
      (monthlyMicros === null && r.amountMicros > 0 && r.state === 'locked'))
  const tightest = [...rows].sort(
    (x, y) => x.remainingMicros - y.remainingMicros,
  )
  const blocker = tightest.find(blocks)
  // Another team's budget never outranks one that counts this create.
  const row =
    blocker ??
    tightest.find((r) => r.applies && exceeds(r)) ??
    tightest.find(exceeds) ??
    tightest.find((r) => r.applies) ??
    tightest[0] ??
    null
  return {
    monthlyMicros,
    hourlyMicros:
      monthlyMicros === null ? null : hourlyFromMonthly(monthlyMicros),
    currency,
    row,
    blocked: blocker !== undefined,
    over: row !== null && exceeds(row),
  }
}

// ref: 846f7f290ff3
