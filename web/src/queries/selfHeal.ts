// Self-heal switch and probe history: GET/PATCH .../health/self-heal and GET .../health/probes.
import { useQuery } from '@tanstack/react-query'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '@/lib/pollTier'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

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

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useSelfHeal(appName: string) {
  return useQuery({
    queryKey: selfHealKey(appName),
    queryFn: ({ signal }) =>
      request<AppSelfHeal>(`${base(appName)}/self-heal`, {
        signal: readSignal(signal),
      }),
  })
}

export function useSetSelfHeal(appName: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (override: SelfHealOverride) =>
      request<AppSelfHeal>(`${base(appName)}/self-heal`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ override }),
      }),
    invalidate: [selfHealKey(appName)],
  })
}

export function useAppProbes(appName: string) {
  return useQuery({
    queryKey: [...appKeys.detail(appName), 'probes'] as const,
    queryFn: ({ signal }) =>
      request<AppProbes>(`${base(appName)}/probes`, {
        signal: readSignal(signal),
      }),
    refetchInterval: pollMs('steady'),
  })
}

// ref: 99d41e786631
