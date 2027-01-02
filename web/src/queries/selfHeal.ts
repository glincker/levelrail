// Self-heal switch and probe history: GET/PATCH .../health/self-heal and GET .../health/probes.
import { useQuery } from '@tanstack/react-query'
import { appKeys } from './apps'
import { pollMs } from '@/lib/pollTier'
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '@/lib/apiRequest'

export type SelfHealOverride = 'inherit' | 'on' | 'off'

export interface AppSelfHeal {
  name: string
  override: SelfHealOverride
  instance_default: boolean
  enabled: boolean
  source: 'override' | 'app_spec' | 'instance_default'
}

export interface ProbeSample {
  at: string
  kind: 'liveness' | 'startup'
  target: string
  outcome: 'pass' | 'fail' | 'timeout'
  reason?: string
  latency_ms: number
  restart_skipped?: boolean
}

export interface AppProbes {
  name: string
  limit: number
  results: ProbeSample[]
}

const base = (appName: string) =>
  `/api/v1/apps/${encodeURIComponent(appName)}/health`

const selfHealKey = (appName: string) =>
  [...appKeys.detail(appName), 'self-heal'] as const

export function useSelfHeal(appName: string) {
  return useQuery({
    queryKey: selfHealKey(appName),
    queryFn: ({ signal }) =>
      apiRequest<AppSelfHeal>(`${base(appName)}/self-heal`, {
        signal,
        fallbackMessage: 'request failed',
      }),
  })
}

export function useSetSelfHeal(appName: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (override: SelfHealOverride) =>
      apiRequest<AppSelfHeal>(`${base(appName)}/self-heal`, {
        method: 'PATCH',
        body: { override },
        fallbackMessage: 'request failed',
      }),
    invalidate: [selfHealKey(appName)],
  })
}

export function useAppProbes(appName: string) {
  return useQuery({
    queryKey: [...appKeys.detail(appName), 'probes'] as const,
    queryFn: ({ signal }) =>
      apiRequest<AppProbes>(`${base(appName)}/probes`, {
        signal,
        fallbackMessage: 'request failed',
      }),
    refetchInterval: pollMs('steady'),
  })
}

// ref: 99d41e786631
