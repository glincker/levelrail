import { useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface TestGateResult {
  detected: boolean
  plan?: { ecosystem: string; evidence: string }
  reason?: string
  path?: string
  yaml?: string
  digest?: string
  pipeline_exists: boolean
  deploys_gated: boolean
  gate_available: boolean
  gate_reason?: string
  pull_request?: { number: number; url: string }
}

export interface TestGateApply {
  mode: 'store' | 'pull_request' | 'gate'
  gate: boolean
  digest: string
}

const url = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}/test-gate`

export function useTestGate(appName: string, enabled: boolean) {
  return useQuery<TestGateResult, Error>({
    queryKey: ['test-gate', appName] as const,
    queryFn: ({ signal }) =>
      apiRequest<TestGateResult>(url(appName), {
        signal,
        fallbackMessage: 'check for tests failed',
      }),
    enabled,
    retry: false,
  })
}

export function useApplyTestGate(appName: string) {
  const client = useQueryClient()
  return useApiMutation<TestGateResult, TestGateApply>({
    fn: (body) =>
      apiRequest<TestGateResult>(url(appName), {
        method: 'POST',
        body,
        fallbackMessage: 'apply test gate failed',
      }),
    invalidate: [],
    onSuccess: (data) => {
      client.setQueryData(['test-gate', appName], data)
    },
  })
}

// ref: c72e2dc16bdd
