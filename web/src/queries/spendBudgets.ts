import { queryOptions, useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '../lib/apiRequest'
import { decimalToMicros } from '../lib/spendMoney'

export type SpendScope = 'instance' | 'team' | 'user'
export type SpendState = 'ok' | 'warning' | 'locked' | 'unset'

export interface SpendBudget {
  id: string
  scopeType: string
  scopeId: string
  provider: string
  amountMicros: number
  currency: string
  enforcement: string
  warnPercent: number
  maxPricePerServer: string
  note: string
  version: number
}

export interface SpendSummaryRow {
  budgetId: string
  scopeType: string
  scopeId: string
  provider: string
  amountMicros: number
  committedMicros: number
  remainingMicros: number
  currency: string
  percent: number
  state: SpendState
  enforcement: string
  unpricedServers: number
  applies: boolean
  servers: SpendServer[]
  serversRestricted: boolean
}

export interface SpendServer {
  id: string
  name: string
  size: string
  provider: string
  priceMicros: number
  currency: string
}

type Rec = Record<string, unknown>
const rec = (v: unknown): Rec =>
  typeof v === 'object' && v !== null && !Array.isArray(v) ? (v as Rec) : {}
const str = (v: unknown): string => (typeof v === 'string' ? v : '')
const num = (v: unknown): number => (typeof v === 'number' ? v : 0)
const micros = (v: unknown): number => decimalToMicros(str(v)) ?? 0
const list = (v: unknown): unknown[] => (Array.isArray(v) ? v : [])

export const spendBudgetKeys = {
  all: ['spend-budgets'] as const,
  list: () => [...spendBudgetKeys.all, 'list'] as const,
  summary: () => [...spendBudgetKeys.all, 'summary'] as const,
}

export function parseSpendBudgets(body: unknown): SpendBudget[] {
  return list(rec(body).items).map((raw) => {
    const b = rec(raw)
    return {
      id: str(b.id),
      scopeType: str(b.scope_type),
      scopeId: str(b.scope_id),
      provider: str(b.provider),
      amountMicros: micros(b.amount),
      currency: str(b.currency),
      enforcement: str(b.enforcement),
      warnPercent: num(b.warn_threshold_percent),
      maxPricePerServer: str(b.max_price_per_server),
      note: str(b.note),
      version: num(b.version),
    }
  })
}

const STATES: readonly SpendState[] = ['ok', 'warning', 'locked', 'unset']

export function parseSpendSummary(body: unknown): SpendSummaryRow[] {
  return list(rec(body).scopes).map((raw) => {
    const r = rec(raw)
    return {
      budgetId: str(r.budget_id),
      scopeType: str(r.scope_type),
      scopeId: str(r.scope_id),
      provider: str(r.provider),
      amountMicros: micros(r.amount),
      committedMicros: micros(r.committed),
      remainingMicros: micros(r.remaining),
      currency: str(r.currency),
      percent: num(r.percent),
      state: STATES.find((s) => s === r.state) ?? 'ok',
      enforcement: str(r.enforcement),
      unpricedServers: num(r.unpriced_servers),
      // Older servers omit the flag, so keep blocking.
      applies: r.applies !== false,
      servers: list(r.servers).map((v) => {
        const s = rec(v)
        return {
          id: str(s.id),
          name: str(s.name),
          size: str(s.size),
          provider: str(s.provider),
          priceMicros: micros(s.monthly_price),
          currency: str(s.currency),
        }
      }),
      serversRestricted: r.servers_restricted === true,
    }
  })
}

export function spendBudgetsQueryOptions() {
  return queryOptions({
    queryKey: spendBudgetKeys.list(),
    queryFn: async ({ signal }) =>
      parseSpendBudgets(
        await apiRequest('/api/v1/spend-budgets', {
          fallbackMessage: 'load spend budgets failed',
          signal,
        }),
      ),
  })
}

export function spendSummaryQueryOptions() {
  return queryOptions({
    queryKey: spendBudgetKeys.summary(),
    queryFn: async ({ signal }) =>
      parseSpendSummary(
        await apiRequest('/api/v1/spend-budgets/summary', {
          fallbackMessage: 'load spend summary failed',
          signal,
        }),
      ),
  })
}

export function useSpendBudgets() {
  return useQuery(spendBudgetsQueryOptions())
}

export function useSpendSummary() {
  return useQuery(spendSummaryQueryOptions())
}

export interface SpendBudgetInput {
  scopeType: SpendScope
  scopeId: string
  provider: string
  amount: string
  currency: string
  enforcement: string
  warnPercent: number
  maxPricePerServer: string
  note: string
  version: number
}

export function usePutSpendBudget() {
  return useApiMutation({
    fn: (v: SpendBudgetInput) =>
      apiRequest('/api/v1/spend-budgets', {
        method: 'PUT',
        body: {
          scope_type: v.scopeType,
          scope_id: v.scopeId,
          provider: v.provider,
          amount: v.amount,
          currency: v.currency,
          enforcement: v.enforcement,
          warn_threshold_percent: v.warnPercent,
          // The write replaces the row, so unedited limits must be sent back.
          max_price_per_server: v.maxPricePerServer,
          note: v.note,
          version: v.version,
        },
        fallbackMessage: 'save spend budget failed',
      }),
    invalidate: [spendBudgetKeys.all, ['node-providers', 'hub']],
  })
}

export function useDeleteSpendBudget() {
  return useApiMutation({
    fn: (id: string) =>
      apiRequest(`/api/v1/spend-budgets/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'delete spend budget failed',
      }),
    invalidate: [spendBudgetKeys.all, ['node-providers', 'hub']],
  })
}

// ref: 67ecbd92c0e7
