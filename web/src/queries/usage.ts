// Queries and mutations for /api/v1/usage: cost showback, prices and budgets.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  UsageBudget,
  UsageBudgets,
  UsagePeriod,
  UsageReport,
  UsageSettings,
  UsageSettingsUpdate,
} from '../types/usage'
import { apiRequest } from '@/lib/apiRequest'

export const usageKeys = {
  all: ['usage'] as const,
  report: (period: UsagePeriod) =>
    [...usageKeys.all, 'report', period] as const,
  settings: () => [...usageKeys.all, 'settings'] as const,
  budgets: () => [...usageKeys.all, 'budgets'] as const,
}

export function usageReportQueryOptions(period: UsagePeriod) {
  return queryOptions({
    queryKey: usageKeys.report(period),
    queryFn: ({ signal }) =>
      apiRequest<UsageReport>(`/api/v1/usage/report?period=${period}`, {
        signal,
        fallbackMessage: 'fetch usage report failed',
      }),
    staleTime: 60_000,
  })
}

export function useUsageReport(period: UsagePeriod, enabled = true) {
  return useQuery({ ...usageReportQueryOptions(period), enabled })
}

// A 403 means the caller is not an instance admin: the page hides prices
// rather than showing an error.
export function useUsageSettings() {
  return useQuery({
    queryKey: usageKeys.settings(),
    queryFn: ({ signal }) =>
      apiRequest<UsageSettings>('/api/v1/usage/settings', {
        signal,
        fallbackMessage: 'fetch usage prices failed',
      }),
    retry: false,
    staleTime: 60_000,
  })
}

export function useSaveUsageSettings() {
  const qc = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (update: UsageSettingsUpdate) =>
      apiRequest<UsageSettings>('/api/v1/usage/settings', {
        method: 'PUT',
        body: update,
        fallbackMessage: 'save usage prices failed',
      }),
    onSuccess: (data) => {
      qc.setQueryData(usageKeys.settings(), data)
      void qc.invalidateQueries({ queryKey: [...usageKeys.all, 'report'] })
      void qc.invalidateQueries({ queryKey: usageKeys.budgets() })
      // The cost explorer prices servers from the same settings.
      void qc.invalidateQueries({ queryKey: ['costs'] })
    },
  })
}

export function useUsageBudgets() {
  return useQuery({
    queryKey: usageKeys.budgets(),
    queryFn: ({ signal }) =>
      apiRequest<UsageBudgets>('/api/v1/usage/budgets', {
        signal,
        fallbackMessage: 'fetch budgets failed',
      }),
    staleTime: 60_000,
  })
}

export function useSaveUsageBudget() {
  const qc = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (b: {
      scope: 'project' | 'team'
      scope_id: string
      monthly: number
      warn_pct: number
    }) =>
      apiRequest<UsageBudget>('/api/v1/usage/budgets', {
        method: 'PUT',
        body: b,
        fallbackMessage: 'save budget failed',
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: usageKeys.budgets() })
    },
  })
}

export function useDeleteUsageBudget() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) =>
      apiRequest<void>(`/api/v1/usage/budgets/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'delete budget failed',
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: usageKeys.budgets() })
    },
  })
}
