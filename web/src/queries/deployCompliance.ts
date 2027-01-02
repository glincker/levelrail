import { useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type {
  Compliance,
  FixResult,
  PolicyException,
  PolicyPreset,
} from '../types/deployCompliance'
import { deployPolicyKeys, type PolicyRuleId } from './deployPolicies'
import { useApiMutation } from './useApiMutation'
import { CATALOG_STALE_MS } from '../lib/queryStale'

const BASE = '/api/v1/deploy-policies'

export const complianceKeys = {
  all: [...deployPolicyKeys.all, 'compliance'] as const,
  list: (project: string) => [...complianceKeys.all, project] as const,
  presets: () => [...deployPolicyKeys.all, 'presets'] as const,
}

export function usePolicyPresets() {
  return useQuery({
    queryKey: complianceKeys.presets(),
    staleTime: CATALOG_STALE_MS,
    queryFn: async ({ signal }) => {
      const body = await apiRequest<{ presets: PolicyPreset[] }>(
        `${BASE}/presets`,
        { signal, fallbackMessage: 'load presets failed' },
      )
      return Array.isArray(body?.presets) ? body.presets : []
    },
    retry: false,
  })
}

export function useCompliance(project: string) {
  return useQuery({
    queryKey: complianceKeys.list(project),
    queryFn: async ({ signal }) => {
      const q = project ? `?project=${encodeURIComponent(project)}` : ''
      const body = await apiRequest<Compliance>(`${BASE}/compliance${q}`, {
        signal,
        fallbackMessage: 'compliance check failed',
      })
      // An unreadable answer must never read as every app passing.
      if (!Array.isArray(body?.apps))
        throw new Error('compliance returned an unknown answer')
      return body
    },
    retry: false,
  })
}

export function runFix(
  app: string,
  code: string,
  dryRun: boolean,
  expectedPlanHash?: string,
) {
  return apiRequest<FixResult>(`${BASE}/fixes`, {
    method: 'POST',
    body: {
      app,
      code,
      dry_run: dryRun,
      expected_plan_hash: expectedPlanHash,
    },
    fallbackMessage: 'fix failed',
  })
}

export function useRefreshCompliance() {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: complianceKeys.all })
}

export function useAllowException() {
  return useApiMutation({
    fn: (v: {
      app: string
      rule: PolicyRuleId
      reason: string
      expires_at: string
    }) =>
      apiRequest<PolicyException>(`${BASE}/exceptions`, {
        method: 'POST',
        body: v,
        fallbackMessage: 'allow failed',
      }),
    invalidate: [complianceKeys.all],
    meta: { errorToast: false },
  })
}

export function useRemoveException() {
  return useApiMutation({
    fn: (id: string | number) =>
      apiRequest<null>(`${BASE}/exceptions/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'remove failed',
      }),
    invalidate: [complianceKeys.all],
  })
}

// ref: f1534fca7eef
